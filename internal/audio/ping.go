package audio

import (
	"bytes"
	"encoding/binary"
	"math"
)

// pcmTone generates raw 16-bit mono PCM (no header) for a single frequency
// with an exponential decay envelope. This is a faithful port of the
// original NovaBot ping synthesis.
func pcmTone(freq float64, durationMs int, sampleRate int) []byte {
	numSamples := (sampleRate * durationMs) / 1000
	if numSamples <= 0 {
		return nil
	}
	buf := new(bytes.Buffer)
	for i := 0; i < numSamples; i++ {
		t := float64(i) / float64(sampleRate)
		envelope := math.Exp(-4.0 * float64(i) / float64(numSamples))
		sample := math.Sin(2.0*math.Pi*freq*t) * envelope
		val := int16(sample * 32767.0)
		_ = binary.Write(buf, binary.LittleEndian, val)
	}
	return buf.Bytes()
}

// wrapWAV prepends a standard RIFF/WAVE header to raw mono 16-bit PCM.
func wrapWAV(pcm []byte, sampleRate, numChannels, bitsPerSample int) []byte {
	buf := new(bytes.Buffer)
	numSamples := len(pcm) / (numChannels * bitsPerSample / 8)
	dataSize := numSamples * numChannels * (bitsPerSample / 8)
	fileSize := 36 + dataSize

	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(fileSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))                                      // PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(numChannels))                            // channels
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))                             // sample rate
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*numChannels*bitsPerSample/8)) // byte rate
	_ = binary.Write(buf, binary.LittleEndian, uint16(numChannels*bitsPerSample/8))            // block align
	_ = binary.Write(buf, binary.LittleEndian, uint16(bitsPerSample))                          // bits per sample
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(pcm)
	return buf.Bytes()
}

// GeneratePing returns the original NovaBot wake-word confirmation ping:
// a single 1 kHz decaying tone, 100 ms, at the given sample rate.
func GeneratePing(sampleRate int) []byte {
	pcm := pcmTone(1000.0, 100, sampleRate)
	return wrapWAV(pcm, sampleRate, 1, 16)
}

// GenerateConfirmation returns the original NovaBot two-tone confirmation:
// 880 Hz for 120 ms followed immediately by 1320 Hz for 200 ms, in one WAV.
func GenerateConfirmation(sampleRate int) []byte {
	pcm := append(
		pcmTone(880.0, 120, sampleRate),
		pcmTone(1320.0, 200, sampleRate)...,
	)
	return wrapWAV(pcm, sampleRate, 1, 16)
}
