package audio

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestEncodeWAVInt16(t *testing.T) {
	samples := []int16{0, 1000, -1000, 32767, -32768}
	wav := EncodeWAVInt16(samples, 16000)
	if len(wav) != 44+len(samples)*2 {
		t.Fatalf("unexpected wav size: %d", len(wav))
	}
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatal("invalid RIFF/WAVE header")
	}
	sr := binary.LittleEndian.Uint32(wav[24:28])
	if sr != 16000 {
		t.Fatalf("expected 16000 Hz, got %d", sr)
	}
	dataLen := binary.LittleEndian.Uint32(wav[40:44])
	if int(dataLen) != len(samples)*2 {
		t.Fatalf("expected data len %d, got %d", len(samples)*2, dataLen)
	}
}

func TestRMSInt16(t *testing.T) {
	silence := make([]int16, 160)
	if got := RMSInt16(silence); got != 0 {
		t.Fatalf("expected 0 RMS for silence, got %v", got)
	}

	full := []int16{32767, -32767, 32767, -32767}
	got := RMSInt16(full)
	if math.Abs(got-1.0) > 0.001 {
		t.Fatalf("expected ~1.0 RMS, got %v", got)
	}
}

func TestGenerateChime(t *testing.T) {
	chime := GenerateChime(16000, 880, 140, 0.2)
	if len(chime) != 2240 {
		t.Fatalf("expected 2240 samples, got %d", len(chime))
	}
	if chime[0] != 0 {
		t.Fatalf("expected fade-in starting at 0, got %d", chime[0])
	}
	if RMSInt16(chime) <= 0.01 {
		t.Fatal("expected non-silent chime")
	}
}
