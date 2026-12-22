package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadProjectConfig(t *testing.T) {
	cfgPath := filepath.Join("..", "..", "config.yaml")
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("failed to load project config.yaml: %v", err)
	}
	if cfg.WakeWord.Name != "hey_nova" {
		t.Fatalf("expected wake word hey_nova, got %q", cfg.WakeWord.Name)
	}
	if !filepath.IsAbs(cfg.WakeWord.ModelPath) {
		t.Fatalf("expected resolved absolute path, got %q", cfg.WakeWord.ModelPath)
	}
	if cfg.Audio.SampleRate != 16000 {
		t.Fatalf("expected 16000 Hz, got %d", cfg.Audio.SampleRate)
	}
	if cfg.TTS.SpeakerID != 0 {
		t.Fatalf("expected speaker_id 0, got %d", cfg.TTS.SpeakerID)
	}
}

func TestVoiceAliasOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.yaml")
	content := []byte("tts:\n  voice_name: expr-voice-4-m\n")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if cfg.TTS.SpeakerID != 4 {
		t.Fatalf("expected speaker_id 4 for expr-voice-4-m, got %d", cfg.TTS.SpeakerID)
	}
}

func TestEnvOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.yaml")
	if err := os.WriteFile(path, []byte(""), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOVABOT_WAKE_THRESHOLD", "0.72")
	t.Setenv("NOVABOT_TTS_SPEAKER_ID", "6")
	t.Setenv("NOVABOT_LOG_LEVEL", "DEBUG")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if cfg.WakeWord.Threshold < 0.71 || cfg.WakeWord.Threshold > 0.73 {
		t.Fatalf("unexpected threshold: %v", cfg.WakeWord.Threshold)
	}
	if cfg.TTS.SpeakerID != 6 {
		t.Fatalf("expected speaker_id 6, got %d", cfg.TTS.SpeakerID)
	}
	if cfg.Logging.Level != "DEBUG" {
		t.Fatalf("expected DEBUG, got %s", cfg.Logging.Level)
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	cfg := Default()
	cfg.WakeWord.Threshold = 1.5
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for threshold > 1")
	}

	cfg = Default()
	cfg.Audio.SampleRate = 48000
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for non-16kHz sample rate")
	}

	cfg = Default()
	cfg.TTS.VoiceName = "does-not-exist"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for unknown voice_name")
	}
}
