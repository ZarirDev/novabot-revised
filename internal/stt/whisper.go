package stt

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"novabot/internal/config"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-linux"
)

// Whisper wraps sherpa-onnx's offline Whisper recognizer.
type Whisper struct {
	cfg        config.STTConfig
	logger     *slog.Logger
	recognizer *sherpa.OfflineRecognizer
}

// NewWhisper initializes Whisper Tiny using sherpa-onnx.
func NewWhisper(cfg config.STTConfig, logger *slog.Logger) (*Whisper, error) {
	debug := 0
	if cfg.Debug {
		debug = 1
	}

	sCfg := sherpa.OfflineRecognizerConfig{
		FeatConfig: sherpa.FeatureConfig{
			SampleRate: 16000,
			FeatureDim: 80,
		},
		ModelConfig: sherpa.OfflineModelConfig{
			Whisper: sherpa.OfflineWhisperModelConfig{
				Encoder:      cfg.EncoderPath,
				Decoder:      cfg.DecoderPath,
				Language:     cfg.Language,
				Task:         cfg.Task,
				TailPaddings: cfg.TailPaddingsMS,
			},
			Tokens:     cfg.TokensPath,
			NumThreads: cfg.NumThreads,
			Provider:   cfg.Provider,
			Debug:      debug,
		},
	}

	rec := sherpa.NewOfflineRecognizer(&sCfg)
	if rec == nil {
		return nil, fmt.Errorf("failed to initialize sherpa-onnx Whisper recognizer (encoder=%s)", cfg.EncoderPath)
	}

	logger.Info("whisper STT ready",
		"encoder", cfg.EncoderPath,
		"decoder", cfg.DecoderPath,
		"language", cfg.Language,
		"threads", cfg.NumThreads,
	)
	return &Whisper{
		cfg:        cfg,
		logger:     logger,
		recognizer: rec,
	}, nil
}

// Transcribe converts mono 16kHz float32 PCM samples in [-1, 1] into English text.
func (w *Whisper) Transcribe(samples []float32, sampleRate int) (string, time.Duration, error) {
	start := time.Now()
	if len(samples) == 0 {
		return "", 0, nil
	}

	stream := sherpa.NewOfflineStream(w.recognizer)
	if stream == nil {
		return "", 0, fmt.Errorf("failed to create sherpa-onnx offline stream")
	}
	defer sherpa.DeleteOfflineStream(stream)

	stream.AcceptWaveform(sampleRate, samples)
	w.recognizer.Decode(stream)

	res := stream.GetResult()
	elapsed := time.Since(start)
	if res == nil {
		return "", elapsed, nil
	}

	text := strings.TrimSpace(res.Text)
	if w.cfg.FilterHallucinations && w.isHallucination(text) {
		w.logger.Debug("filtered whisper hallucination", "raw", text)
		return "", elapsed, nil
	}
	if len(text) < w.cfg.MinTranscriptChars {
		return "", elapsed, nil
	}
	return text, elapsed, nil
}

func (w *Whisper) isHallucination(text string) bool {
	if text == "" {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, pat := range w.cfg.HallucinationPats {
		if lower == strings.ToLower(strings.TrimSpace(pat)) {
			return true
		}
	}
	return false
}

// Close releases the underlying sherpa-onnx recognizer.
func (w *Whisper) Close() {
	if w != nil && w.recognizer != nil {
		sherpa.DeleteOfflineRecognizer(w.recognizer)
		w.recognizer = nil
	}
}
