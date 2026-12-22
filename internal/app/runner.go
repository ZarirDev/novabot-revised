package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"novabot/internal/audio"
	"novabot/internal/config"
	"novabot/internal/stt"
	"novabot/internal/tts"
	"novabot/internal/wakeword"
)

// Runner orchestrates the wake-word -> record -> Whisper STT -> KittenTTS echo loop.
type Runner struct {
	cfg    *config.Config
	logger *slog.Logger
	wake   *wakeword.Detector
	stt    *stt.Whisper
	tts    *tts.Kitten
}

func NewRunner(cfg *config.Config, logger *slog.Logger, wake *wakeword.Detector, sttEngine *stt.Whisper, ttsEngine *tts.Kitten) *Runner {
	return &Runner{
		cfg:    cfg,
		logger: logger,
		wake:   wake,
		stt:    sttEngine,
		tts:    ttsEngine,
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

		// 2. Play optional chime.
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

		if r.cfg.Recording.PauseBeforeSpeechMS > 0 {
			if !sleepCtx(ctx, time.Duration(r.cfg.Recording.PauseBeforeSpeechMS)*time.Millisecond) {
				return nil
			}
		}

		// 3. Record utterance using RMS VAD / adaptive noise floor.
		utterance, err := r.recordUtterance(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			r.logger.Warn("recording failed", "err", err)
			continue
		}
		if len(utterance) == 0 {
			r.logger.Info("no speech detected before timeout")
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
		if r.cfg.Logging.EnableTiming {
			r.logger.Info("transcription complete",
				"text", text,
				"audio_sec", fmt.Sprintf("%.2f", float64(len(utterance))/float64(r.cfg.Audio.SampleRate)),
				"elapsed_ms", sttElapsed.Milliseconds(),
			)
		} else {
			r.logger.Info("transcription complete", "text", text)
		}

		// 5. Echo back with KittenTTS.
		reply := text
		if reply == "" {
			reply = r.cfg.App.EmptyTranscriptReply
		} else if r.cfg.App.EchoPrefix != "" {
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
	frameSamples := sr * 50 / 1000 // 50ms frames for responsive VAD
	frame := make([]int16, frameSamples)

	preRollFrames := r.cfg.Recording.PreRollMS / 50
	if preRollFrames < 0 {
		preRollFrames = 0
	}
	preRoll := make([][]int16, 0, preRollFrames)

	initialTimeout := time.Duration(r.cfg.Recording.InitialSilenceTimeoutMS) * time.Millisecond
	endSilence := time.Duration(r.cfg.Recording.EndSilenceTimeoutMS) * time.Millisecond
	minSpeech := time.Duration(r.cfg.Recording.MinSpeechMS) * time.Millisecond
	maxDur := time.Duration(r.cfg.Recording.MaxDurationMS) * time.Millisecond

	start := time.Now()
	var speechStart time.Time
	var lastVoice time.Time
	speechActive := false
	noiseFloor := r.cfg.Recording.SilenceRMSThreshold / 2.5
	var recorded []int16

	r.logger.Info("recording utterance...")

	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Since(start) >= maxDur {
			r.logger.Debug("recording hit max duration")
			break
		}
		if err := capture.ReadInt16(frame, r.cfg.Audio.InputGain, r.cfg.Audio.DCOffsetRemoval); err != nil {
			return nil, fmt.Errorf("read recording frame: %w", err)
		}

		rms := audio.RMSInt16(frame)
		threshold := r.cfg.Recording.SilenceRMSThreshold
		if r.cfg.Recording.AdaptiveNoiseFloor.Enabled {
			a := r.cfg.Recording.AdaptiveNoiseFloor
			est := noiseFloor * a.Multiplier
			if est < a.MinThreshold {
				est = a.MinThreshold
			}
			if est > a.MaxThreshold {
				est = a.MaxThreshold
			}
			threshold = est
		}

		isSpeech := rms >= threshold
		if !speechActive {
			if isSpeech {
				speechActive = true
				speechStart = time.Now()
				lastVoice = speechStart
				for _, prev := range preRoll {
					recorded = append(recorded, prev...)
				}
				recorded = append(recorded, frame...)
				r.logger.Debug("speech started", "rms", fmt.Sprintf("%.4f", rms), "threshold", fmt.Sprintf("%.4f", threshold))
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
					return nil, nil
				}
			}
		} else {
			recorded = append(recorded, frame...)
			if isSpeech {
				lastVoice = time.Now()
			} else if time.Since(lastVoice) >= endSilence {
				if time.Since(speechStart) >= minSpeech {
					r.logger.Debug("speech ended", "duration_ms", time.Since(speechStart).Milliseconds())
					break
				}
				// Too short (e.g. cough/click); reset and keep listening.
				speechActive = false
				recorded = recorded[:0]
			}
		}
	}

	if !speechActive {
		return nil, nil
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
