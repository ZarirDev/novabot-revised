package tts

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"novabot/internal/config"

	sherpa "github.com/k2-fsa/sherpa-onnx-go-linux"
)

// Kitten wraps sherpa-onnx's offline KittenTTS engine.
type Kitten struct {
	cfg    config.TTSConfig
	logger *slog.Logger
	engine *sherpa.OfflineTts
}

// SynthesizedAudio holds generated mono float32 PCM samples and sample rate.
type SynthesizedAudio struct {
	Samples    []float32
	SampleRate int
}

// NewKitten initializes KittenTTS via sherpa-onnx.
func NewKitten(cfg config.TTSConfig, logger *slog.Logger) (*Kitten, error) {
	debug := 0
	if cfg.Debug {
		debug = 1
	}

	var modelCfg sherpa.OfflineTtsModelConfig
	if cfg.Engine == "kitten" {
		modelCfg = sherpa.OfflineTtsModelConfig{
			Kitten: sherpa.OfflineTtsKittenModelConfig{
				Model:       cfg.ModelPath,
				Voices:      cfg.VoicesPath,
				Tokens:      cfg.TokensPath,
				DataDir:     cfg.DataDir,
				LengthScale: cfg.LengthScale,
			},
			NumThreads: cfg.NumThreads,
			Provider:   cfg.Provider,
			Debug:      debug,
		}
	} else {
		modelCfg = sherpa.OfflineTtsModelConfig{
			Vits: sherpa.OfflineTtsVitsModelConfig{
				Model:       cfg.ModelPath,
				Tokens:      cfg.TokensPath,
				DataDir:     cfg.DataDir,
				NoiseScale:  cfg.NoiseScale,
				NoiseScaleW: cfg.NoiseScaleW,
				LengthScale: cfg.LengthScale,
			},
			NumThreads: cfg.NumThreads,
			Provider:   cfg.Provider,
			Debug:      debug,
		}
	}

	tCfg := sherpa.OfflineTtsConfig{
		Model: modelCfg,
	}

	engine := sherpa.NewOfflineTts(&tCfg)
	if engine == nil {
		return nil, fmt.Errorf("failed to initialize %s TTS (model=%s)", cfg.Engine, cfg.ModelPath)
	}

	logger.Info("TTS ready",
		"engine", cfg.Engine,
		"model", cfg.ModelPath,
		"sample_rate", engine.SampleRate(),
		"num_speakers", engine.NumSpeakers(),
		"speaker_id", cfg.SpeakerID,
		"speed", cfg.Speed,
	)
	return &Kitten{
		cfg:    cfg,
		logger: logger,
		engine: engine,
	}, nil
}

// Synthesize converts text into mono float32 waveform samples.
func (k *Kitten) Synthesize(text string) (*SynthesizedAudio, time.Duration, error) {
	start := time.Now()
	clean := strings.TrimSpace(text)
	if clean == "" {
		return nil, 0, nil
	}
	if k.cfg.MaxChars > 0 && len(clean) > k.cfg.MaxChars {
		clean = clean[:k.cfg.MaxChars]
	}

	audio := k.engine.Generate(clean, k.cfg.SpeakerID, k.cfg.Speed)
	elapsed := time.Since(start)
	if audio == nil || len(audio.Samples) == 0 {
		return nil, elapsed, fmt.Errorf("kitten TTS returned empty audio for %q", clean)
	}

	out := make([]float32, len(audio.Samples))
	copy(out, audio.Samples)
	return &SynthesizedAudio{
		Samples:    out,
		SampleRate: audio.SampleRate,
	}, elapsed, nil
}

// Close releases the underlying sherpa-onnx TTS engine.
func (k *Kitten) Close() {
	if k != nil && k.engine != nil {
		sherpa.DeleteOfflineTts(k.engine)
		k.engine = nil
	}
}
