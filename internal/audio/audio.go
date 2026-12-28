package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
)

// ResolveBackend picks a concrete audio backend name for "auto".
func ResolveBackend(requested string, isCapture bool) (string, error) {
	req := strings.ToLower(strings.TrimSpace(requested))
	if req != "" && req != "auto" {
		return req, nil
	}

	var candidates []struct {
		name string
		bin  string
	}
	if isCapture {
		candidates = []struct {
			name string
			bin  string
		}{
			{"pipewire", "pw-record"},
			{"pulse", "parec"},
			{"alsa", "arecord"},
		}
	} else {
		candidates = []struct {
			name string
			bin  string
		}{
			{"pipewire", "pw-play"},
			{"pulse", "paplay"},
			{"alsa", "aplay"},
		}
	}

	for _, c := range candidates {
		if _, err := exec.LookPath(c.bin); err == nil {
			return c.name, nil
		}
	}
	return "", fmt.Errorf("no audio backend found (checked pw-record/pw-play, parec/paplay, arecord/aplay)")
}

// CaptureStream continuously reads mono 16-bit signed LE PCM from a subprocess.
type CaptureStream struct {
	Backend string
	cmd     *exec.Cmd
	stdout  io.ReadCloser
	dcMean  float64
	dcInit  bool
}

// StartCapture launches the configured capture backend and streams raw s16le PCM.
func StartCapture(ctx context.Context, backend, device, customCmd string, sampleRate int) (*CaptureStream, error) {
	resolved, err := ResolveBackend(backend, true)
	if err != nil {
		return nil, err
	}

	var cmd *exec.Cmd
	useCustomDevice := device != "" && !strings.EqualFold(device, "default")

	switch resolved {
	case "pipewire":
		args := []string{
			"--rate", fmt.Sprintf("%d", sampleRate),
			"--channels", "1",
			"--format", "s16",
			"--raw",
		}
		if useCustomDevice {
			args = append(args, "--target", device)
		}
		args = append(args, "-")
		cmd = exec.CommandContext(ctx, "pw-record", args...)
	case "pulse":
		args := []string{
			"--raw",
			"--rate=" + fmt.Sprintf("%d", sampleRate),
			"--channels=1",
			"--format=s16le",
		}
		if useCustomDevice {
			args = append(args, "--device="+device)
		}
		cmd = exec.CommandContext(ctx, "parec", args...)
	case "alsa":
		args := []string{
			"-q",
			"-t", "raw",
			"-f", "S16_LE",
			"-c", "1",
			"-r", fmt.Sprintf("%d", sampleRate),
		}
		if useCustomDevice {
			args = append(args, "-D", device)
		}
		args = append(args, "-")
		cmd = exec.CommandContext(ctx, "arecord", args...)
	case "command":
		cmd = exec.CommandContext(ctx, "sh", "-c", customCmd)
	default:
		return nil, fmt.Errorf("unsupported capture backend %q", resolved)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open capture stdout pipe: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start capture (%s): %w (%s)", resolved, err, strings.TrimSpace(stderr.String()))
	}

	return &CaptureStream{
		Backend: resolved,
		cmd:     cmd,
		stdout:  stdout,
	}, nil
}

// ReadInt16 reads exactly len(dst) mono s16le samples, applying optional DC
// offset removal and gain scaling.
func (s *CaptureStream) ReadInt16(dst []int16, gain float32, removeDC bool) error {
	raw := make([]byte, len(dst)*2)
	if _, err := io.ReadFull(s.stdout, raw); err != nil {
		return err
	}
	for i := range dst {
		v := float64(int16(binary.LittleEndian.Uint16(raw[i*2 : i*2+2])))
		if removeDC {
			if !s.dcInit {
				s.dcMean = v
				s.dcInit = true
			} else {
				s.dcMean += (v - s.dcMean) * 0.001
			}
			v -= s.dcMean
		}
		if gain != 1.0 {
			v *= float64(gain)
		}
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		dst[i] = int16(v)
	}
	return nil
}

// Close terminates the capture subprocess cleanly.
func (s *CaptureStream) Close() error {
	if s == nil {
		return nil
	}
	_ = s.stdout.Close()
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		_ = s.cmd.Wait()
	}
	return nil
}

// PlayWAV plays an in-memory WAV buffer using the configured playback backend.
func PlayWAV(ctx context.Context, backend, device, customCmd string, wavData []byte) error {
	resolved, err := ResolveBackend(backend, false)
	if err != nil {
		return err
	}

	useCustomDevice := device != "" && !strings.EqualFold(device, "default")
	var cmd *exec.Cmd
	var tmpFile string
	defer func() {
		if tmpFile != "" {
			_ = os.Remove(tmpFile)
		}
	}()

	writeTemp := func() (string, error) {
		f, err := os.CreateTemp("", "novabot-*.wav")
		if err != nil {
			return "", err
		}
		if _, err := f.Write(wavData); err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			return "", err
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(f.Name())
			return "", err
		}
		return f.Name(), nil
	}

	switch resolved {
	case "pipewire":
		tmpFile, err = writeTemp()
		if err != nil {
			return fmt.Errorf("write temp wav: %w", err)
		}
		args := []string{}
		if useCustomDevice {
			args = append(args, "--target", device)
		}
		args = append(args, tmpFile)
		cmd = exec.CommandContext(ctx, "pw-play", args...)
	case "pulse":
		args := []string{}
		if useCustomDevice {
			args = append(args, "--device="+device)
		}
		cmd = exec.CommandContext(ctx, "paplay", args...)
		cmd.Stdin = bytes.NewReader(wavData)
	case "alsa":
		args := []string{"-q"}
		if useCustomDevice {
			args = append(args, "-D", device)
		}
		args = append(args, "-")
		cmd = exec.CommandContext(ctx, "aplay", args...)
		cmd.Stdin = bytes.NewReader(wavData)
	case "command":
		if strings.Contains(customCmd, "{file}") {
			tmpFile, err = writeTemp()
			if err != nil {
				return fmt.Errorf("write temp wav: %w", err)
			}
			replaced := strings.ReplaceAll(customCmd, "{file}", tmpFile)
			cmd = exec.CommandContext(ctx, "sh", "-c", replaced)
		} else {
			cmd = exec.CommandContext(ctx, "sh", "-c", customCmd)
			cmd.Stdin = bytes.NewReader(wavData)
		}
	default:
		return fmt.Errorf("unsupported playback backend %q", resolved)
	}

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("playback (%s) failed: %w (%s)", resolved, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// PlayFloat32 encodes mono float32 samples in [-1, 1] as a WAV and plays them.
// The final gain is the per-call volume multiplied by the master output volume.
func PlayFloat32(ctx context.Context, backend, device, customCmd string, samples []float32, sampleRate int, volume float32) error {
	master := VolumeFloat()
	scaled := make([]int16, len(samples))
	for i, s := range samples {
		v := float64(s) * float64(volume) * master
		if v > 1.0 {
			v = 1.0
		} else if v < -1.0 {
			v = -1.0
		}
		scaled[i] = int16(math.Round(v * 32767.0))
	}
	return PlayWAV(ctx, backend, device, customCmd, EncodeWAVInt16(scaled, sampleRate))
}

// EncodeWAVInt16 encodes mono s16le samples into a standard RIFF/WAVE payload.
func EncodeWAVInt16(samples []int16, sampleRate int) []byte {
	dataSize := len(samples) * 2
	var buf bytes.Buffer
	buf.Grow(44 + dataSize)

	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))           // PCM chunk size
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // PCM format
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))   // sample rate
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2)) // byte rate
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))            // block align
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))           // bits per sample
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	for _, s := range samples {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}

// Int16ToFloat32 converts s16le samples into normalized [-1.0, 1.0] float32.
func Int16ToFloat32(samples []int16) []float32 {
	out := make([]float32, len(samples))
	for i, s := range samples {
		out[i] = float32(s) / 32768.0
	}
	return out
}

// RMSInt16 returns normalized RMS energy in [0.0, 1.0].
func RMSInt16(samples []int16) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, s := range samples {
		f := float64(s) / 32768.0
		sum += f * f
	}
	return math.Sqrt(sum / float64(len(samples)))
}

// GenerateChime produces a soft sine-wave notification tone with fade in/out.
func GenerateChime(sampleRate int, freqHz float64, durationMS int, volume float64) []int16 {
	n := sampleRate * durationMS / 1000
	if n <= 0 {
		return nil
	}
	out := make([]int16, n)
	fadeSamples := n / 8
	if fadeSamples < 1 {
		fadeSamples = 1
	}
	for i := 0; i < n; i++ {
		env := 1.0
		if i < fadeSamples {
			env = float64(i) / float64(fadeSamples)
		} else if i >= n-fadeSamples {
			env = float64(n-i) / float64(fadeSamples)
		}
		t := float64(i) / float64(sampleRate)
		// Subtle harmonic blend for a clean chime.
		wave := 0.75*math.Sin(2*math.Pi*freqHz*t) + 0.25*math.Sin(2*math.Pi*freqHz*1.5*t)
		val := wave * env * volume
		if val > 1 {
			val = 1
		} else if val < -1 {
			val = -1
		}
		out[i] = int16(val * 32767.0)
	}
	return out
}
