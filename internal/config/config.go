package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the complete typed configuration for NovaBot.
type Config struct {
	App       AppConfig       `yaml:"app"`
	WakeWord  WakeWordConfig  `yaml:"wake_word"`
	STT       STTConfig       `yaml:"stt"`
	TTS       TTSConfig       `yaml:"tts"`
	Audio     AudioConfig     `yaml:"audio"`
	Recording RecordingConfig `yaml:"recording"`
	Runtime   RuntimeConfig   `yaml:"runtime"`
	Logging   LoggingConfig   `yaml:"logging"`

	// ConfigDir is the directory containing the loaded config file, used to
	// resolve relative model/log paths.
	ConfigDir string `yaml:"-"`
}

type AppConfig struct {
	Name                 string `yaml:"name"`
	PrintBanner          bool   `yaml:"print_banner"`
	CooldownMS           int    `yaml:"cooldown_ms"`
	StartupGreeting      string `yaml:"startup_greeting"`
	EchoPrefix           string `yaml:"echo_prefix"`
	EmptyTranscriptReply string `yaml:"empty_transcript_reply"`
	// Wake sound played when the wake word is detected.
	// "none", "chime", "ping", or "both". Default: "ping" (original NovaBot sound).
	WakeSound string      `yaml:"wake_sound"`
	WakeChime ChimeConfig `yaml:"wake_chime"`
}

type ChimeConfig struct {
	Enabled     bool    `yaml:"enabled"`
	FrequencyHz float64 `yaml:"frequency_hz"`
	DurationMS  int     `yaml:"duration_ms"`
	Volume      float64 `yaml:"volume"`
}

type WakeWordConfig struct {
	Name                    string  `yaml:"name"`
	ModelPath               string  `yaml:"model_path"`
	MelspectrogramModelPath string  `yaml:"melspectrogram_model_path"`
	EmbeddingModelPath      string  `yaml:"embedding_model_path"`
	Threshold               float32 `yaml:"threshold"`
	ConsecutiveHits         int     `yaml:"consecutive_hits"`
	FrameSamples            int     `yaml:"frame_samples"`
	MelStepFrames           int     `yaml:"mel_step_frames"`
	EmbeddingWindow         int     `yaml:"embedding_window"`
	InputName               string  `yaml:"input_name"`
	OutputName              string  `yaml:"output_name"`
	NormalizeInputPCM       bool    `yaml:"normalize_input_pcm"`
	MelNormDivisor          float32 `yaml:"mel_norm_divisor"`
	MelNormOffset           float32 `yaml:"mel_norm_offset"`
	NumThreads              int     `yaml:"num_threads"`
	LogScores               bool    `yaml:"log_scores"`
	LogScoresIntervalMS     int     `yaml:"log_scores_interval_ms"`
	ResetOnTrigger          bool    `yaml:"reset_on_trigger"`
}

type STTConfig struct {
	ModelDir             string   `yaml:"model_dir"`
	EncoderPath          string   `yaml:"encoder_path"`
	DecoderPath          string   `yaml:"decoder_path"`
	TokensPath           string   `yaml:"tokens_path"`
	Language             string   `yaml:"language"`
	Task                 string   `yaml:"task"`
	NumThreads           int      `yaml:"num_threads"`
	Provider             string   `yaml:"provider"`
	Debug                bool     `yaml:"debug"`
	TailPaddingsMS       int      `yaml:"tail_paddings_ms"`
	MinTranscriptChars   int      `yaml:"min_transcript_chars"`
	FilterHallucinations bool     `yaml:"filter_hallucinations"`
	HallucinationPats    []string `yaml:"hallucination_patterns"`
}

type TTSConfig struct {
	Engine          string  `yaml:"engine"`
	ModelDir        string  `yaml:"model_dir"`
	ModelPath       string  `yaml:"model_path"`
	VoicesPath      string  `yaml:"voices_path"`
	TokensPath      string  `yaml:"tokens_path"`
	DataDir         string  `yaml:"data_dir"`
	SpeakerID       int     `yaml:"speaker_id"`
	VoiceName       string  `yaml:"voice_name"`
	Speed           float32 `yaml:"speed"`
	LengthScale     float32 `yaml:"length_scale"`
	NoiseScale      float32 `yaml:"noise_scale"`
	NoiseScaleW     float32 `yaml:"noise_scale_w"`
	Volume          float32 `yaml:"volume"`
	NumThreads      int     `yaml:"num_threads"`
	Provider        string  `yaml:"provider"`
	Debug           bool    `yaml:"debug"`
	MaxChars        int     `yaml:"max_chars"`
	SaveLastWavPath string  `yaml:"save_last_wav_path"`
}

type AudioConfig struct {
	CaptureBackend  string  `yaml:"capture_backend"`
	PlaybackBackend string  `yaml:"playback_backend"`
	InputDevice     string  `yaml:"input_device"`
	OutputDevice    string  `yaml:"output_device"`
	SampleRate      int     `yaml:"sample_rate"`
	Channels        int     `yaml:"channels"`
	CaptureCommand  string  `yaml:"capture_command"`
	PlaybackCommand string  `yaml:"playback_command"`
	InputGain       float32 `yaml:"input_gain"`
	DCOffsetRemoval bool    `yaml:"dc_offset_removal"`
}

type RecordingConfig struct {
	PauseBeforeSpeechMS     int                `yaml:"pause_before_speech_ms"`
	InitialSilenceTimeoutMS int                `yaml:"initial_silence_timeout_ms"`
	EndSilenceTimeoutMS     int                `yaml:"end_silence_timeout_ms"`
	MinSpeechMS             int                `yaml:"min_speech_ms"`
	MaxDurationMS           int                `yaml:"max_duration_ms"`
	PreRollMS               int                `yaml:"pre_roll_ms"`
	SilenceRMSThreshold     float64            `yaml:"silence_rms_threshold"`
	PostSpeechWaitMS        int                `yaml:"post_speech_wait_ms"`
	VADFrameMS              int                `yaml:"vad_frame_ms"`
	SpeechEndFactor         float64            `yaml:"speech_end_factor"`
	AdaptiveNoiseFloor      AdaptiveNoiseFloor `yaml:"adaptive_noise_floor"`
	SaveLastWavPath         string             `yaml:"save_last_wav_path"`
}

type AdaptiveNoiseFloor struct {
	Enabled      bool    `yaml:"enabled"`
	Multiplier   float64 `yaml:"multiplier"`
	MinThreshold float64 `yaml:"min_threshold"`
	MaxThreshold float64 `yaml:"max_threshold"`
	Alpha        float64 `yaml:"alpha"`
}

type RuntimeConfig struct {
	OnnxRuntimeLibPath string `yaml:"onnxruntime_lib_path"`
}

type LoggingConfig struct {
	Level        string `yaml:"level"`
	Format       string `yaml:"format"`
	File         string `yaml:"file"`
	AddSource    bool   `yaml:"add_source"`
	EnableTiming bool   `yaml:"enable_timing"`
}

// KnownKittenVoices maps friendly voice names to KittenTTS nano v0.1 speaker IDs.
var KnownKittenVoices = map[string]int{
	"expr-voice-2-m": 0,
	"expr-voice-2-f": 1,
	"expr-voice-3-m": 2,
	"expr-voice-3-f": 3,
	"expr-voice-4-m": 4,
	"expr-voice-4-f": 5,
	"expr-voice-5-m": 6,
	"expr-voice-5-f": 7,
}

// Default returns a Config populated with sensible defaults.
func Default() *Config {
	return &Config{
		App: AppConfig{
			Name:                 "NovaBot",
			PrintBanner:          true,
			CooldownMS:           800,
			EmptyTranscriptReply: "I didn't catch that.",
			WakeSound:            "ping",
			WakeChime: ChimeConfig{
				Enabled:     true,
				FrequencyHz: 880,
				DurationMS:  140,
				Volume:      0.20,
			},
		},
		WakeWord: WakeWordConfig{
			Name:                    "hey_nova",
			ModelPath:               "./model/hey_nova.onnx",
			MelspectrogramModelPath: "./model/melspectrogram.onnx",
			EmbeddingModelPath:      "./model/embedding_model.onnx",
			Threshold:               0.45,
			ConsecutiveHits:         1,
			FrameSamples:            1280,
			MelStepFrames:           8,
			EmbeddingWindow:         16,
			InputName:               "onnx::Flatten_0",
			OutputName:              "39",
			NormalizeInputPCM:       false,
			MelNormDivisor:          10.0,
			MelNormOffset:           2.0,
			NumThreads:              1,
			LogScoresIntervalMS:     1000,
			ResetOnTrigger:          true,
		},
		STT: STTConfig{
			ModelDir:             "./model/sherpa-onnx-whisper-tiny.en",
			EncoderPath:          "./model/sherpa-onnx-whisper-tiny.en/tiny.en-encoder.int8.onnx",
			DecoderPath:          "./model/sherpa-onnx-whisper-tiny.en/tiny.en-decoder.int8.onnx",
			TokensPath:           "./model/sherpa-onnx-whisper-tiny.en/tiny.en-tokens.txt",
			Language:             "en",
			Task:                 "transcribe",
			NumThreads:           2,
			Provider:             "cpu",
			TailPaddingsMS:       100,
			MinTranscriptChars:   1,
			FilterHallucinations: true,
			HallucinationPats: []string{
				"[BLANK_AUDIO]", "[MUSIC]", "[APPLAUSE]", "[LAUGHTER]",
				"(music)", "(applause)", "(laughter)",
				"Thank you.", "Thanks for watching!",
			},
		},
		TTS: TTSConfig{
			Engine:      "piper",
			ModelDir:    "./model/vits-piper-en_US-lessac-medium",
			ModelPath:   "./model/vits-piper-en_US-lessac-medium/en_US-lessac-medium.onnx",
			TokensPath:  "./model/vits-piper-en_US-lessac-medium/tokens.txt",
			DataDir:     "./model/vits-piper-en_US-lessac-medium/espeak-ng-data",
			SpeakerID:   0,
			Speed:       1.0,
			LengthScale: 1.0,
			NoiseScale:  0.667,
			NoiseScaleW: 0.8,
			Volume:      1.0,
			NumThreads:  2,
			Provider:    "cpu",
			MaxChars:    500,
		},
		Audio: AudioConfig{
			CaptureBackend:  "auto",
			PlaybackBackend: "auto",
			InputDevice:     "default",
			OutputDevice:    "default",
			SampleRate:      16000,
			Channels:        1,
			InputGain:       1.0,
			DCOffsetRemoval: true,
		},
		Recording: RecordingConfig{
			PauseBeforeSpeechMS:     80,
			InitialSilenceTimeoutMS: 5000,
			EndSilenceTimeoutMS:     300,
			MinSpeechMS:             200,
			MaxDurationMS:           15000,
			PreRollMS:               300,
			SilenceRMSThreshold:     0.012,
			PostSpeechWaitMS:        500,
			VADFrameMS:              30,
			SpeechEndFactor:         1.15,
			AdaptiveNoiseFloor: AdaptiveNoiseFloor{
				Enabled:      true,
				Multiplier:   2.8,
				MinThreshold: 0.010,
				MaxThreshold: 0.080,
				Alpha:        0.08,
			},
		},
		Logging: LoggingConfig{
			Level:        "INFO",
			Format:       "text",
			EnableTiming: true,
		},
	}
}

// Load reads a YAML configuration file, applies NOVABOT_* env overrides,
// resolves relative paths, and validates all fields.
func Load(path string) (*Config, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve config path %q: %w", path, err)
	}

	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("read config file %q: %w", absPath, err)
	}

	cfg := Default()
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse config yaml %q: %w", absPath, err)
	}

	cfg.ConfigDir = filepath.Dir(absPath)
	cfg.applyEnvOverrides()
	cfg.resolvePaths()

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func (c *Config) applyEnvOverrides() {
	if v := os.Getenv("NOVABOT_WAKE_THRESHOLD"); v != "" {
		if f, err := strconv.ParseFloat(v, 32); err == nil {
			c.WakeWord.Threshold = float32(f)
		}
	}
	if v := os.Getenv("NOVABOT_WAKE_MODEL"); v != "" {
		c.WakeWord.ModelPath = v
	}
	if v := os.Getenv("NOVABOT_TTS_SPEAKER_ID"); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			c.TTS.SpeakerID = i
		}
	}
	if v := os.Getenv("NOVABOT_TTS_VOICE"); v != "" {
		c.TTS.VoiceName = v
	}
	if v := os.Getenv("NOVABOT_AUDIO_BACKEND"); v != "" {
		c.Audio.CaptureBackend = v
		c.Audio.PlaybackBackend = v
	}
	if v := os.Getenv("NOVABOT_INPUT_DEVICE"); v != "" {
		c.Audio.InputDevice = v
	}
	if v := os.Getenv("NOVABOT_OUTPUT_DEVICE"); v != "" {
		c.Audio.OutputDevice = v
	}
	if v := os.Getenv("NOVABOT_ORT_LIB"); v != "" {
		c.Runtime.OnnxRuntimeLibPath = v
	}
	if v := os.Getenv("NOVABOT_LOG_LEVEL"); v != "" {
		c.Logging.Level = v
	}
}

func (c *Config) resolve(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return filepath.Join(c.ConfigDir, p)
}

func (c *Config) resolvePaths() {
	c.WakeWord.ModelPath = c.resolve(c.WakeWord.ModelPath)
	c.WakeWord.MelspectrogramModelPath = c.resolve(c.WakeWord.MelspectrogramModelPath)
	c.WakeWord.EmbeddingModelPath = c.resolve(c.WakeWord.EmbeddingModelPath)

	c.STT.ModelDir = c.resolve(c.STT.ModelDir)
	if c.STT.EncoderPath == "" && c.STT.ModelDir != "" {
		c.STT.EncoderPath = filepath.Join(c.STT.ModelDir, "tiny.en-encoder.int8.onnx")
	} else {
		c.STT.EncoderPath = c.resolve(c.STT.EncoderPath)
	}
	if c.STT.DecoderPath == "" && c.STT.ModelDir != "" {
		c.STT.DecoderPath = filepath.Join(c.STT.ModelDir, "tiny.en-decoder.int8.onnx")
	} else {
		c.STT.DecoderPath = c.resolve(c.STT.DecoderPath)
	}
	if c.STT.TokensPath == "" && c.STT.ModelDir != "" {
		c.STT.TokensPath = filepath.Join(c.STT.ModelDir, "tiny.en-tokens.txt")
	} else {
		c.STT.TokensPath = c.resolve(c.STT.TokensPath)
	}

	c.TTS.Engine = strings.ToLower(strings.TrimSpace(c.TTS.Engine))
	if c.TTS.Engine == "" {
		c.TTS.Engine = "piper"
	}
	c.TTS.ModelDir = c.resolve(c.TTS.ModelDir)
	if c.TTS.ModelPath == "" && c.TTS.ModelDir != "" {
		if c.TTS.Engine == "kitten" {
			c.TTS.ModelPath = filepath.Join(c.TTS.ModelDir, "model.fp16.onnx")
		} else {
			c.TTS.ModelPath = filepath.Join(c.TTS.ModelDir, "en_US-lessac-medium.onnx")
		}
	} else {
		c.TTS.ModelPath = c.resolve(c.TTS.ModelPath)
	}
	if c.TTS.VoicesPath == "" && c.TTS.ModelDir != "" && c.TTS.Engine == "kitten" {
		c.TTS.VoicesPath = filepath.Join(c.TTS.ModelDir, "voices.bin")
	} else {
		c.TTS.VoicesPath = c.resolve(c.TTS.VoicesPath)
	}
	if c.TTS.TokensPath == "" && c.TTS.ModelDir != "" {
		c.TTS.TokensPath = filepath.Join(c.TTS.ModelDir, "tokens.txt")
	} else {
		c.TTS.TokensPath = c.resolve(c.TTS.TokensPath)
	}
	if c.TTS.DataDir == "" && c.TTS.ModelDir != "" {
		c.TTS.DataDir = filepath.Join(c.TTS.ModelDir, "espeak-ng-data")
	} else {
		c.TTS.DataDir = c.resolve(c.TTS.DataDir)
	}
	c.TTS.SaveLastWavPath = c.resolve(c.TTS.SaveLastWavPath)

	c.Recording.SaveLastWavPath = c.resolve(c.Recording.SaveLastWavPath)
	c.Runtime.OnnxRuntimeLibPath = c.resolve(c.Runtime.OnnxRuntimeLibPath)
	c.Logging.File = c.resolve(c.Logging.File)
}

// Validate checks configuration constraints and resolves voice aliases.
func (c *Config) Validate() error {
	if c.WakeWord.Threshold <= 0 || c.WakeWord.Threshold > 1 {
		return fmt.Errorf("wake_word.threshold must be in (0, 1], got %v", c.WakeWord.Threshold)
	}
	if c.WakeWord.ConsecutiveHits < 1 {
		return fmt.Errorf("wake_word.consecutive_hits must be >= 1, got %d", c.WakeWord.ConsecutiveHits)
	}
	if c.WakeWord.FrameSamples <= 0 {
		return fmt.Errorf("wake_word.frame_samples must be > 0, got %d", c.WakeWord.FrameSamples)
	}
	if c.WakeWord.MelStepFrames <= 0 {
		return fmt.Errorf("wake_word.mel_step_frames must be > 0, got %d", c.WakeWord.MelStepFrames)
	}
	if c.WakeWord.EmbeddingWindow <= 0 {
		return fmt.Errorf("wake_word.embedding_window must be > 0, got %d", c.WakeWord.EmbeddingWindow)
	}
	if c.WakeWord.MelNormDivisor == 0 {
		return fmt.Errorf("wake_word.mel_norm_divisor must be non-zero")
	}
	if c.WakeWord.NumThreads < 1 {
		return fmt.Errorf("wake_word.num_threads must be >= 1")
	}

	if c.STT.NumThreads < 1 {
		return fmt.Errorf("stt.num_threads must be >= 1")
	}

	if c.TTS.Engine != "piper" && c.TTS.Engine != "kitten" {
		return fmt.Errorf("tts.engine %q invalid (piper|kitten)", c.TTS.Engine)
	}
	if c.TTS.VoiceName != "" {
		id, ok := KnownKittenVoices[strings.TrimSpace(c.TTS.VoiceName)]
		if !ok {
			return fmt.Errorf("tts.voice_name %q is unknown (valid: expr-voice-{2,3,4,5}-{m,f})", c.TTS.VoiceName)
		}
		c.TTS.SpeakerID = id
	}
	if c.TTS.SpeakerID < 0 {
		return fmt.Errorf("tts.speaker_id must be >= 0, got %d", c.TTS.SpeakerID)
	}
	if c.TTS.Speed <= 0 {
		return fmt.Errorf("tts.speed must be > 0, got %v", c.TTS.Speed)
	}
	if c.TTS.LengthScale <= 0 {
		return fmt.Errorf("tts.length_scale must be > 0, got %v", c.TTS.LengthScale)
	}
	if c.TTS.Volume < 0 || c.TTS.Volume > 4.0 {
		return fmt.Errorf("tts.volume must be in [0, 4.0], got %v", c.TTS.Volume)
	}
	if c.TTS.NumThreads < 1 {
		return fmt.Errorf("tts.num_threads must be >= 1")
	}

	if c.Audio.SampleRate != 16000 {
		return fmt.Errorf("audio.sample_rate must be 16000 (required by openWakeWord and Whisper), got %d", c.Audio.SampleRate)
	}
	if c.Audio.Channels != 1 {
		return fmt.Errorf("audio.channels must be 1 (mono), got %d", c.Audio.Channels)
	}
	if !isValidBackend(c.Audio.CaptureBackend) {
		return fmt.Errorf("audio.capture_backend %q invalid (auto|pipewire|pulse|alsa|command)", c.Audio.CaptureBackend)
	}
	if !isValidBackend(c.Audio.PlaybackBackend) {
		return fmt.Errorf("audio.playback_backend %q invalid (auto|pipewire|pulse|alsa|command)", c.Audio.PlaybackBackend)
	}
	if c.Audio.CaptureBackend == "command" && strings.TrimSpace(c.Audio.CaptureCommand) == "" {
		return fmt.Errorf("audio.capture_command must be set when capture_backend is \"command\"")
	}
	if c.Audio.PlaybackBackend == "command" && strings.TrimSpace(c.Audio.PlaybackCommand) == "" {
		return fmt.Errorf("audio.playback_command must be set when playback_backend is \"command\"")
	}

	if c.Recording.MaxDurationMS < 500 {
		return fmt.Errorf("recording.max_duration_ms must be >= 500")
	}
	if c.Recording.SilenceRMSThreshold < 0 || c.Recording.SilenceRMSThreshold > 1 {
		return fmt.Errorf("recording.silence_rms_threshold must be in [0, 1]")
	}
	if c.Recording.PostSpeechWaitMS < 0 {
		return fmt.Errorf("recording.post_speech_wait_ms must be >= 0")
	}
	if c.Recording.VADFrameMS < 10 {
		return fmt.Errorf("recording.vad_frame_ms must be >= 10")
	}
	if c.Recording.SpeechEndFactor <= 0 || c.Recording.SpeechEndFactor > 2 {
		return fmt.Errorf("recording.speech_end_factor must be in (0, 2], got %v", c.Recording.SpeechEndFactor)
	}

	switch strings.ToUpper(c.Logging.Level) {
	case "DEBUG", "INFO", "WARN", "WARNING", "ERROR":
	default:
		return fmt.Errorf("logging.level %q invalid (DEBUG|INFO|WARN|ERROR)", c.Logging.Level)
	}
	switch strings.ToLower(c.Logging.Format) {
	case "text", "json":
	default:
		return fmt.Errorf("logging.format %q invalid (text|json)", c.Logging.Format)
	}
	switch strings.ToLower(c.App.WakeSound) {
	case "none", "chime", "ping", "both":
	default:
		return fmt.Errorf("app.wake_sound %q invalid (none|chime|ping|both)", c.App.WakeSound)
	}
	return nil
}

func isValidBackend(b string) bool {
	switch strings.ToLower(b) {
	case "auto", "pipewire", "pulse", "alsa", "command":
		return true
	default:
		return false
	}
}

// CheckModelFiles returns a list of missing required model files/directories.
func (c *Config) CheckModelFiles() []string {
	type entry struct {
		label string
		path  string
		isDir bool
	}
	checks := []entry{
		{"wake_word.model_path", c.WakeWord.ModelPath, false},
		{"wake_word.melspectrogram_model_path", c.WakeWord.MelspectrogramModelPath, false},
		{"wake_word.embedding_model_path", c.WakeWord.EmbeddingModelPath, false},
		{"stt.encoder_path", c.STT.EncoderPath, false},
		{"stt.decoder_path", c.STT.DecoderPath, false},
		{"stt.tokens_path", c.STT.TokensPath, false},
		{"tts.model_path", c.TTS.ModelPath, false},
		{"tts.tokens_path", c.TTS.TokensPath, false},
		{"tts.data_dir", c.TTS.DataDir, true},
	}
	if c.TTS.Engine == "kitten" {
		checks = append(checks, entry{"tts.voices_path", c.TTS.VoicesPath, false})
	}

	var missing []string
	for _, ch := range checks {
		info, err := os.Stat(ch.path)
		if err != nil {
			missing = append(missing, fmt.Sprintf("%s (%s)", ch.label, ch.path))
			continue
		}
		if ch.isDir && !info.IsDir() {
			missing = append(missing, fmt.Sprintf("%s (%s is not a directory)", ch.label, ch.path))
		}
	}
	return missing
}
