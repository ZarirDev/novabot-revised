package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"novabot/internal/actions"
	"novabot/internal/audio"
	"novabot/internal/config"
	"novabot/internal/nlu"
	"novabot/internal/stt"
	"novabot/internal/tts"
	"novabot/internal/wakeword"
)

// Runner orchestrates the wake-word -> record -> Whisper STT -> NLU -> action loop.
type Runner struct {
	cfg    *config.Config
	logger *slog.Logger
	wake   *wakeword.Detector
	stt    *stt.Whisper
	tts    *tts.Kitten
	clf    *nlu.IntentClassifier
	disp   *actions.Dispatcher
}

func NewRunner(cfg *config.Config, logger *slog.Logger, wake *wakeword.Detector, sttEngine *stt.Whisper, ttsEngine *tts.Kitten, clf *nlu.IntentClassifier, disp *actions.Dispatcher) *Runner {
	return &Runner{
		cfg:    cfg,
		logger: logger,
		wake:   wake,
		stt:    sttEngine,
		tts:    ttsEngine,
		clf:    clf,
		disp:   disp,
	}
}

// Run executes the voice echo loop until ctx is canceled.
func (r *Runner) Run(ctx context.Context) error {
	if r.cfg.App.StartupGreeting != "" {
		if err := r.speak(ctx, r.cfg.App.StartupGreeting); err != nil {
			r.logger.Warn("startup greeting playback failed", "err", err)
		}
	}

	for {
		if ctx.Err() != nil {
			return nil
		}

		// 1. Open mic and listen for wake word.
		capture, err := audio.StartCapture(
			ctx,
			r.cfg.Audio.CaptureBackend,
			r.cfg.Audio.InputDevice,
			r.cfg.Audio.CaptureCommand,
			r.cfg.Audio.SampleRate,
		)
		if err != nil {
			return fmt.Errorf("start audio capture: %w", err)
		}
		r.logger.Info("listening for wake word",
			"wake_word", r.cfg.WakeWord.Name,
			"backend", capture.Backend,
			"threshold", r.cfg.WakeWord.Threshold,
		)

		score, detected, err := r.waitForWakeWord(ctx, capture)
		if err != nil {
			_ = capture.Close()
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if !detected {
			_ = capture.Close()
			return nil
		}
		r.logger.Info("wake word detected!", "name", r.cfg.WakeWord.Name, "score", fmt.Sprintf("%.3f", score))

		// Stop capture during chime/pause to avoid feedback or stale buffered frames.
		_ = capture.Close()

		// 2. Play optional wake sound.
		wakeSound := strings.ToLower(r.cfg.App.WakeSound)
		if wakeSound == "ping" || wakeSound == "both" {
			// Original NovaBot confirmation: 1 kHz ping (100 ms) followed by
			// a two-tone confirmation (880 Hz + 1320 Hz).
			ping := audio.GeneratePing(r.cfg.Audio.SampleRate)
			if err := audio.PlayWAV(ctx, r.cfg.Audio.PlaybackBackend, r.cfg.Audio.OutputDevice, r.cfg.Audio.PlaybackCommand, ping); err != nil {
				r.logger.Warn("wake ping failed", "err", err)
			}
			confirm := audio.GenerateConfirmation(r.cfg.Audio.SampleRate)
			if err := audio.PlayWAV(ctx, r.cfg.Audio.PlaybackBackend, r.cfg.Audio.OutputDevice, r.cfg.Audio.PlaybackCommand, confirm); err != nil {
				r.logger.Warn("wake confirmation failed", "err", err)
			}
		}

		if wakeSound == "chime" || wakeSound == "both" {
			if r.cfg.App.WakeChime.Enabled {
				chime := audio.GenerateChime(
					r.cfg.Audio.SampleRate,
					r.cfg.App.WakeChime.FrequencyHz,
					r.cfg.App.WakeChime.DurationMS,
					r.cfg.App.WakeChime.Volume,
				)
				wav := audio.EncodeWAVInt16(chime, r.cfg.Audio.SampleRate)
				if err := audio.PlayWAV(ctx, r.cfg.Audio.PlaybackBackend, r.cfg.Audio.OutputDevice, r.cfg.Audio.PlaybackCommand, wav); err != nil {
					r.logger.Warn("wake chime failed", "err", err)
				}
			}
		}

		if r.cfg.Recording.PauseBeforeSpeechMS > 0 {
			if !sleepCtx(ctx, time.Duration(r.cfg.Recording.PauseBeforeSpeechMS)*time.Millisecond) {
				return nil
			}
		}

		// 3. Record utterance using RMS VAD / adaptive noise floor.
		// Pause music while recording so the user's voice isn't drowned out.
		musicWasPaused := false
		if r.disp != nil && r.disp.MusicPlaying() {
			if err := r.disp.PauseMusic(); err == nil {
				musicWasPaused = true
				r.logger.Debug("paused music for recording")
			}
		}
		utterance, err := r.recordUtterance(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			r.logger.Warn("recording failed", "err", err)
			if musicWasPaused {
				_ = r.disp.ResumeMusic()
			}
			continue
		}
		if len(utterance) == 0 {
			r.logger.Info("no speech detected before timeout")
			if musicWasPaused {
				_ = r.disp.ResumeMusic()
			}
			continue
		}

		if r.cfg.Recording.SaveLastWavPath != "" {
			if err := os.WriteFile(r.cfg.Recording.SaveLastWavPath, audio.EncodeWAVInt16(utterance, r.cfg.Audio.SampleRate), 0644); err != nil {
				r.logger.Warn("failed to save last recorded wav", "path", r.cfg.Recording.SaveLastWavPath, "err", err)
			}
		}

		// 4. Transcribe with Whisper Tiny.
		samplesF32 := audio.Int16ToFloat32(utterance)
		text, sttElapsed, err := r.stt.Transcribe(samplesF32, r.cfg.Audio.SampleRate)
		if err != nil {
			r.logger.Error("whisper transcription failed", "err", err)
			continue
		}
		text = dedupRepeatedWords(text)
		// Clean the transcript for intent classification: strip punctuation
		// and filler words so "Play, oh, end of the world" matches "play end of the world".
		classifyText := cleanTextForNLU(text)
		if r.cfg.Logging.EnableTiming {
			r.logger.Info("transcription complete",
				"text", text,
				"audio_sec", fmt.Sprintf("%.2f", float64(len(utterance))/float64(r.cfg.Audio.SampleRate)),
				"elapsed_ms", sttElapsed.Milliseconds(),
			)
		} else {
			r.logger.Info("transcription complete", "text", text)
		}
		fmt.Printf("\n>>> You said: %s\n", text)

		// 5. Classify intent and dispatch action.
		reply := text
		var intent string
		if r.clf != nil && text != "" {
			res, err := r.clf.Classify(classifyText)
			if err != nil {
				r.logger.Warn("nlu classify failed", "err", err)
			} else {
				intent = res.Intent
				// Keyword fallback when the classifier is unsure: "play", "pause",
				// "stop", "resume" are unambiguous enough to route directly.
				if intent == "unknown" && res.Confidence < 0.40 {
					if kw := keywordFallback(classifyText); kw != "" {
						intent = kw
						r.logger.Info("nlu keyword fallback", "intent", intent, "text", classifyText)
					}
				}
				r.logger.Info("nlu intent", "intent", intent, "confidence", fmt.Sprintf("%.3f", res.Confidence))
				if r.disp != nil {
					reply = r.disp.Dispatch(actions.Task{Type: intent, Args: map[string]string{"text": text}, Reply: text})
				}
			}
		}
		// Resume music that was paused for recording, unless the command
		// already handled music state (pause/stop/play).
		if musicWasPaused && intent != "pause" && intent != "stop" && intent != "play" {
			if err := r.disp.ResumeMusic(); err == nil {
				r.logger.Debug("resumed music after recording")
			}
		}
		if reply == "" {
			reply = r.cfg.App.EmptyTranscriptReply
		} else if r.cfg.App.EchoPrefix != "" && r.clf == nil {
			reply = r.cfg.App.EchoPrefix + reply
		}
		if reply != "" {
			if err := r.speak(ctx, reply); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				r.logger.Error("TTS playback failed", "err", err)
			}
		}

		// 6. Cooldown so speaker tail doesn't re-trigger wake word.
		r.wake.Reset()
		if r.cfg.App.CooldownMS > 0 {
			if !sleepCtx(ctx, time.Duration(r.cfg.App.CooldownMS)*time.Millisecond) {
				return nil
			}
		}
	}
}

func (r *Runner) waitForWakeWord(ctx context.Context, capture *audio.CaptureStream) (float32, bool, error) {
	frame := make([]int16, r.cfg.WakeWord.FrameSamples)
	var peak float32
	lastLog := time.Now()
	logInterval := time.Duration(r.cfg.WakeWord.LogScoresIntervalMS) * time.Millisecond

	for {
		if ctx.Err() != nil {
			return 0, false, nil
		}
		if err := capture.ReadInt16(frame, r.cfg.Audio.InputGain, r.cfg.Audio.DCOffsetRemoval); err != nil {
			return 0, false, fmt.Errorf("read mic frame: %w", err)
		}
		triggered, score, err := r.wake.ProcessFrame(frame)
		if err != nil {
			return 0, false, err
		}
		if score > peak {
			peak = score
		}
		if r.cfg.WakeWord.LogScores && time.Since(lastLog) >= logInterval {
			r.logger.Info("wake score", "peak", fmt.Sprintf("%.3f", peak), "threshold", r.cfg.WakeWord.Threshold)
			peak = 0
			lastLog = time.Now()
		}
		if triggered {
			return score, true, nil
		}
	}
}

func (r *Runner) recordUtterance(ctx context.Context) ([]int16, error) {
	capture, err := audio.StartCapture(
		ctx,
		r.cfg.Audio.CaptureBackend,
		r.cfg.Audio.InputDevice,
		r.cfg.Audio.CaptureCommand,
		r.cfg.Audio.SampleRate,
	)
	if err != nil {
		return nil, err
	}
	defer capture.Close()

	sr := r.cfg.Audio.SampleRate
	vadFrameMS := r.cfg.Recording.VADFrameMS
	if vadFrameMS <= 0 {
		vadFrameMS = 30
	}
	frameSamples := sr * vadFrameMS / 1000
	if frameSamples <= 0 {
		frameSamples = sr * 30 / 1000
	}
	frame := make([]int16, frameSamples)

	preRollFrames := r.cfg.Recording.PreRollMS / vadFrameMS
	if preRollFrames < 0 {
		preRollFrames = 0
	}
	preRoll := make([][]int16, 0, preRollFrames)

	initialTimeout := time.Duration(r.cfg.Recording.InitialSilenceTimeoutMS) * time.Millisecond
	endSilence := time.Duration(r.cfg.Recording.EndSilenceTimeoutMS) * time.Millisecond
	minSpeech := time.Duration(r.cfg.Recording.MinSpeechMS) * time.Millisecond
	maxDur := time.Duration(r.cfg.Recording.MaxDurationMS) * time.Millisecond
	postSpeechWait := time.Duration(r.cfg.Recording.PostSpeechWaitMS) * time.Millisecond
	speechEndFactor := r.cfg.Recording.SpeechEndFactor
	if speechEndFactor <= 0 {
		speechEndFactor = 1.15
	}

	start := time.Now()
	var speechStart time.Time
	var lastVoice time.Time
	noiseFloor := r.cfg.Recording.SilenceRMSThreshold / 2.5
	var recorded []int16

	// phase: 0 = waiting for speech, 1 = recording speech, 2 = post-speech wait
	phase := 0

	r.logger.Info("recording utterance...",
		"vad_frame_ms", vadFrameMS,
		"frame_samples", frameSamples,
		"silence_rms_threshold", r.cfg.Recording.SilenceRMSThreshold,
		"end_silence_timeout_ms", r.cfg.Recording.EndSilenceTimeoutMS,
		"post_speech_wait_ms", r.cfg.Recording.PostSpeechWaitMS,
		"speech_end_factor", speechEndFactor,
	)

	frameCount := 0
	lastDebugLog := time.Now()

	threshold := func() float64 {
		t := r.cfg.Recording.SilenceRMSThreshold
		if r.cfg.Recording.AdaptiveNoiseFloor.Enabled {
			a := r.cfg.Recording.AdaptiveNoiseFloor
			est := noiseFloor * a.Multiplier
			if est < a.MinThreshold {
				est = a.MinThreshold
			}
			if est > a.MaxThreshold {
				est = a.MaxThreshold
			}
			t = est
		}
		return t
	}

	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Since(start) >= maxDur {
			r.logger.Warn("recording hit max duration", "elapsed_ms", time.Since(start).Milliseconds())
			break
		}
		if err := capture.ReadInt16(frame, r.cfg.Audio.InputGain, r.cfg.Audio.DCOffsetRemoval); err != nil {
			return nil, fmt.Errorf("read recording frame: %w", err)
		}

		rms := audio.RMSInt16(frame)
		thr := threshold()
		isSpeech := rms >= thr
		frameCount++

		// Per-frame debug: log RMS vs threshold every 100ms while recording.
		if r.cfg.Logging.EnableTiming && time.Since(lastDebugLog) >= 100*time.Millisecond {
			r.logger.Debug("vad frame",
				"frame", frameCount,
				"phase", phase,
				"rms", fmt.Sprintf("%.5f", rms),
				"threshold", fmt.Sprintf("%.5f", thr),
				"is_speech", isSpeech,
				"voice_factor", fmt.Sprintf("%.3f", thr*speechEndFactor),
				"rms_above_factor", rms >= thr*speechEndFactor,
				"noise_floor", fmt.Sprintf("%.5f", noiseFloor),
			)
			lastDebugLog = time.Now()
		}

		switch phase {
		case 0: // waiting for speech
			if isSpeech {
				phase = 1
				speechStart = time.Now()
				lastVoice = speechStart
				for _, prev := range preRoll {
					recorded = append(recorded, prev...)
				}
				recorded = append(recorded, frame...)
				r.logger.Info("speech started",
					"rms", fmt.Sprintf("%.5f", rms),
					"threshold", fmt.Sprintf("%.5f", thr),
					"elapsed_ms", time.Since(start).Milliseconds(),
				)
			} else {
				if r.cfg.Recording.AdaptiveNoiseFloor.Enabled {
					noiseFloor = noiseFloor*(1-r.cfg.Recording.AdaptiveNoiseFloor.Alpha) + rms*r.cfg.Recording.AdaptiveNoiseFloor.Alpha
				}
				if preRollFrames > 0 {
					dup := make([]int16, len(frame))
					copy(dup, frame)
					if len(preRoll) == preRollFrames {
						preRoll = preRoll[1:]
					}
					preRoll = append(preRoll, dup)
				}
				if time.Since(start) >= initialTimeout {
					r.logger.Info("initial silence timeout, no speech detected")
					return nil, nil
				}
			}

		case 1: // recording speech
			recorded = append(recorded, frame...)
			if rms >= thr*speechEndFactor {
				lastVoice = time.Now()
			} else if time.Since(lastVoice) >= endSilence {
				if time.Since(speechStart) < minSpeech {
					phase = 0
					recorded = recorded[:0]
					r.logger.Info("speech too short, resetting",
						"duration_ms", time.Since(speechStart).Milliseconds(),
						"min_speech_ms", minSpeech.Milliseconds(),
					)
					break
				}
				r.logger.Info("speech ended",
					"duration_ms", time.Since(speechStart).Milliseconds(),
					"silence_duration_ms", time.Since(lastVoice).Milliseconds(),
					"end_silence_timeout_ms", endSilence.Milliseconds(),
				)
				goto done
			}
		}
	}

done:
	if len(recorded) == 0 {
		return nil, nil
	}

	// Fixed post-speech wait: no audio monitoring, just a timer.
	// Offline Whisper cannot incrementally detect "new speech", so we cannot
	// gate on the transcription engine. A fixed delay after confirmed speech
	// end avoids background noise retriggering and resetting the wait.
	if postSpeechWait > 0 {
		r.logger.Info("post-speech wait",
			"wait_ms", postSpeechWait.Milliseconds(),
		)
		if !sleepCtx(ctx, postSpeechWait) {
			return nil, nil
		}
	}
	return recorded, nil
}

func (r *Runner) speak(ctx context.Context, text string) error {
	syn, elapsed, err := r.tts.Synthesize(text)
	if err != nil {
		return err
	}
	if syn == nil || len(syn.Samples) == 0 {
		return nil
	}
	if r.cfg.Logging.EnableTiming {
		r.logger.Info("speaking",
			"text", text,
			"audio_sec", fmt.Sprintf("%.2f", float64(len(syn.Samples))/float64(syn.SampleRate)),
			"synth_ms", elapsed.Milliseconds(),
		)
	} else {
		r.logger.Info("speaking", "text", text)
	}

	if r.cfg.TTS.SaveLastWavPath != "" {
		scaled := make([]int16, len(syn.Samples))
		for i, s := range syn.Samples {
			v := s * r.cfg.TTS.Volume
			if v > 1 {
				v = 1
			} else if v < -1 {
				v = -1
			}
			scaled[i] = int16(v * 32767)
		}
		if err := os.WriteFile(r.cfg.TTS.SaveLastWavPath, audio.EncodeWAVInt16(scaled, syn.SampleRate), 0644); err != nil {
			r.logger.Warn("failed to save last tts wav", "path", r.cfg.TTS.SaveLastWavPath, "err", err)
		}
	}

	return audio.PlayFloat32(
		ctx,
		r.cfg.Audio.PlaybackBackend,
		r.cfg.Audio.OutputDevice,
		r.cfg.Audio.PlaybackCommand,
		syn.Samples,
		syn.SampleRate,
		r.cfg.TTS.Volume,
	)
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// dedupRepeatedWords collapses runs of the same word into a single occurrence.
// Whisper Tiny sometimes repeats short phrases (e.g., "stop stop stop stop").
func dedupRepeatedWords(text string) string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return text
	}
	result := make([]string, 0, len(words))
	prev := ""
	for _, w := range words {
		if strings.EqualFold(w, prev) {
			continue
		}
		result = append(result, w)
		prev = w
	}
	return strings.Join(result, " ")
}

// cleanTextForNLU strips punctuation and filler words so intent classification
// is robust to Whisper artifacts like "Play, oh, end of the world, doomsday."
func cleanTextForNLU(text string) string {
	lower := strings.ToLower(text)
	// Remove punctuation except apostrophes.
	var cleaned []rune
	for _, r := range lower {
		if r == ',' || r == '.' || r == '!' || r == '?' || r == ';' || r == ':' || r == '"' || r == '(' || r == ')' {
			cleaned = append(cleaned, ' ')
		} else {
			cleaned = append(cleaned, r)
		}
	}
	words := strings.Fields(string(cleaned))
	fillers := map[string]bool{
		"oh": true, "um": true, "uh": true, "like": true, "well": true, "so": true, "hmm": true, "ah": true, "er": true,
	}
	result := make([]string, 0, len(words))
	for _, w := range words {
		if fillers[w] {
			continue
		}
		result = append(result, w)
	}
	return strings.Join(result, " ")
}

// keywordFallback maps unambiguous command words to intents when the
// classifier confidence is too low. Returns "" if no keyword matches.
func keywordFallback(text string) string {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "pause") || strings.Contains(lower, "stop") {
		return "pause"
	}
	if strings.Contains(lower, "resume") || strings.Contains(lower, "continue") {
		return "resume"
	}
	if strings.Contains(lower, "play") {
		return "play"
	}
	return ""
}
