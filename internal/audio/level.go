package audio

import "math"

// LevelFromPCM16 computes a normalized 0..1 amplitude estimate from little-endian PCM16 samples.
// It returns 0 for empty, malformed, or odd-length buffers.
func LevelFromPCM16(chunk []byte) float64 {
	if len(chunk) == 0 || len(chunk)%2 != 0 {
		return 0
	}

	var sumSquares float64
	sampleCount := len(chunk) / 2
	for i := 0; i < len(chunk); i += 2 {
		sample := int16(uint16(chunk[i]) | uint16(chunk[i+1])<<8)
		f := float64(sample)
		sumSquares += f * f
	}

	rms := math.Sqrt(sumSquares / float64(sampleCount))
	level := rms / float64(math.MaxInt16)
	if level < 0 {
		return 0
	}
	if level > 1 {
		return 1
	}
	return level
}
