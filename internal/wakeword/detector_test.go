package wakeword

import (
	"encoding/binary"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"novabot/internal/config"
)

func loadTestWAVInt16(t *testing.T, path string) []int16 {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	pos := 12
	var pcm []byte
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if id == "data" {
			pcm = data[pos : pos+sz]
			break
		}
		pos += sz
		if sz%2 == 1 {
			pos++
		}
	}
	if len(pcm) == 0 {
		t.Fatalf("no PCM data in %s", path)
	}
	out := make([]int16, len(pcm)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(pcm[i*2 : i*2+2]))
	}
	return out
}

func TestOpenWakeWordPipelineEndToEnd(t *testing.T) {
	cfg, err := config.Load(filepath.Join("..", "..", "config.yaml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if missing := cfg.CheckModelFiles(); len(missing) > 0 {
		t.Skipf("missing models: %v", missing)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	det, err := NewDetector(cfg.WakeWord, cfg.Runtime.OnnxRuntimeLibPath, logger)
	if err != nil {
		t.Fatalf("NewDetector failed: %v", err)
	}
	defer det.Close()

	// 1. Feed silence and verify pipeline stays quiet immediately (no step-edge false triggers).
	silence := make([]int16, cfg.WakeWord.FrameSamples)
	var maxSilScore float32
	for i := 0; i < 30; i++ {
		trig, score, err := det.ProcessFrame(silence)
		if err != nil {
			t.Fatalf("silence frame %d failed: %v", i, err)
		}
		if trig {
			t.Fatalf("false trigger on silence frame %d (score=%.4f)", i, score)
		}
		if score > maxSilScore {
			maxSilScore = score
		}
	}
	t.Logf("max silence score (int16-scale): %.6f", maxSilScore)
	if maxSilScore > 0.05 {
		t.Fatalf("expected quiet silence score < 0.05, got %.6f", maxSilScore)
	}

	// 2. Feed real English speech (Whisper test wav) and verify no false trigger.
	det.Reset()
	wavPath := filepath.Join("..", "..", "model", "sherpa-onnx-whisper-tiny.en", "test_wavs", "0.wav")
	samples := loadTestWAVInt16(t, wavPath)
	var maxSpeechScore float32
	for off := 0; off+cfg.WakeWord.FrameSamples <= len(samples); off += cfg.WakeWord.FrameSamples {
		trig, score, err := det.ProcessFrame(samples[off : off+cfg.WakeWord.FrameSamples])
		if err != nil {
			t.Fatalf("speech frame %d failed: %v", off, err)
		}
		if trig {
			t.Fatalf("false trigger on non-wake speech at offset %d (score=%.4f)", off, score)
		}
		if score > maxSpeechScore {
			maxSpeechScore = score
		}
	}
	t.Logf("max non-wake-word speech score (int16-scale): %.6f", maxSpeechScore)
	if maxSpeechScore > 0.15 {
		t.Fatalf("expected low non-wake speech score < 0.15, got %.6f", maxSpeechScore)
	}

	// 3. Optional: if a "hey_nova" test wav exists in /tmp, verify it actually triggers!
	heyNovaWav := "/tmp/hey_nova_test_16k.wav"
	if _, err := os.Stat(heyNovaWav); err == nil {
		det.Reset()
		hs := loadTestWAVInt16(t, heyNovaWav)
		var maxHey float32
		triggered := false
		for off := 0; off+cfg.WakeWord.FrameSamples <= len(hs); off += cfg.WakeWord.FrameSamples {
			trig, score, err := det.ProcessFrame(hs[off : off+cfg.WakeWord.FrameSamples])
			if err != nil {
				t.Fatalf("hey_nova frame failed: %v", err)
			}
			if score > maxHey {
				maxHey = score
			}
			if trig {
				triggered = true
			}
		}
		t.Logf("max 'hey nova' score (int16-scale): %.6f (triggered=%v)", maxHey, triggered)
		if !triggered {
			t.Fatalf("expected 'Hey Nova' audio to trigger wake word (threshold=%.2f, max=%.6f)", cfg.WakeWord.Threshold, maxHey)
		}
	}
}
