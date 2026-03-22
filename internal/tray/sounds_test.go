package tray

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSoundSpecForStart_UsesBundledStartAsset(t *testing.T) {
	spec := soundSpecFor(soundStart)
	if spec.name != "start" {
		t.Fatalf("expected start sound name, got %q", spec.name)
	}
	if !bytes.Equal(spec.data, boostedStartWAV) {
		t.Fatal("expected start sound to use boosted bundled start.wav bytes")
	}
}

func TestSoundSpecForStop_UsesBundledStopAsset(t *testing.T) {
	spec := soundSpecFor(soundStop)
	if spec.name != "stop" {
		t.Fatalf("expected stop sound name, got %q", spec.name)
	}
	if !bytes.Equal(spec.data, boostedStopWAV) {
		t.Fatal("expected stop sound to use boosted bundled stop.wav bytes")
	}
}

func TestPlaySoundDispatchesResolvedAsset(t *testing.T) {
	originalDispatch := soundDispatch
	originalLaunch := soundLaunch
	t.Cleanup(func() {
		soundDispatch = originalDispatch
		soundLaunch = originalLaunch
	})

	dispatched := make(chan []byte, 1)
	soundDispatch = func(data []byte) error {
		dispatched <- append([]byte(nil), data...)
		return nil
	}
	soundLaunch = func(fn func()) {
		fn()
	}

	playSound(soundStop)

	select {
	case got := <-dispatched:
		if !bytes.Equal(got, boostedStopWAV) {
			t.Fatal("expected stop playback to dispatch boosted bundled stop.wav bytes")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for sound dispatch")
	}
}

func TestPlaySoundUsesCapturedDispatchForAsyncPlayback(t *testing.T) {
	originalDispatch := soundDispatch
	originalLaunch := soundLaunch
	t.Cleanup(func() {
		soundDispatch = originalDispatch
		soundLaunch = originalLaunch
	})

	var queued func()
	firstCalled := make(chan struct{}, 1)
	secondCalled := make(chan struct{}, 1)
	soundDispatch = func(data []byte) error {
		firstCalled <- struct{}{}
		return nil
	}
	soundLaunch = func(fn func()) {
		queued = fn
	}

	playSound(soundStart)

	soundDispatch = func(data []byte) error {
		secondCalled <- struct{}{}
		return nil
	}

	if queued == nil {
		t.Fatal("expected sound playback to be queued")
	}

	queued()

	select {
	case <-firstCalled:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for captured dispatch to run")
	}

	select {
	case <-secondCalled:
		t.Fatal("expected queued playback to keep the original dispatcher")
	default:
	}
}

func TestPlaySoundLogsDispatchFailure(t *testing.T) {
	originalDispatch := soundDispatch
	originalLaunch := soundLaunch
	originalLogf := soundLogf
	t.Cleanup(func() {
		soundDispatch = originalDispatch
		soundLaunch = originalLaunch
		soundLogf = originalLogf
	})

	var logs strings.Builder
	soundLaunch = func(fn func()) {
		fn()
	}
	soundDispatch = func(data []byte) error {
		return errors.New("boom")
	}
	soundLogf = func(format string, args ...any) {
		logs.WriteString(fmt.Sprintf(format, args...))
	}

	playSound(soundStart)

	if !strings.Contains(logs.String(), "start sound failed") {
		t.Fatalf("expected failure log for start sound, got %q", logs.String())
	}
}

func TestPlayStartSoundReturnsPromptly(t *testing.T) {
	originalDispatch := soundDispatch
	originalLaunch := soundLaunch
	t.Cleanup(func() {
		soundDispatch = originalDispatch
		soundLaunch = originalLaunch
	})

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	soundDispatch = func(data []byte) error {
		started <- struct{}{}
		<-release
		return nil
	}

	start := time.Now()
	PlayStartSound()
	elapsed := time.Since(start)

	if elapsed > 50*time.Millisecond {
		close(release)
		t.Fatalf("expected PlayStartSound to return promptly, took %s", elapsed)
	}

	select {
	case <-started:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("timed out waiting for async playback dispatch")
	}

	close(release)
}

func TestBoostPCM16WAV_PreservesHeaderAndAmplifiesSamples(t *testing.T) {
	src := append([]byte(nil), tinyPCM16WAV(
		1000, -1000, 4000,
	)...)

	boosted := boostPCM16WAV(src, 2)
	if len(boosted) != len(src) {
		t.Fatalf("expected boosted wav length %d, got %d", len(src), len(boosted))
	}
	if !bytes.Equal(boosted[:44], src[:44]) {
		t.Fatal("expected WAV header to be preserved")
	}

	samples := wavSamples(boosted)
	if samples[0] != 2000 || samples[1] != -2000 || samples[2] != 8000 {
		t.Fatalf("expected amplified samples [2000 -2000 8000], got %v", samples)
	}
}

func TestBoostPCM16WAV_ClampsAtPCM16Range(t *testing.T) {
	boosted := boostPCM16WAV(tinyPCM16WAV(20000, -20000), 2)
	samples := wavSamples(boosted)

	if samples[0] != 32767 || samples[1] != -32768 {
		t.Fatalf("expected PCM16 clamp, got %v", samples)
	}
}

func TestBoostedBundledSounds_AreLouderThanSource(t *testing.T) {
	if samplePeak(boostedStartWAV) <= samplePeak(startWAV) {
		t.Fatalf("expected boosted start wav peak %d to exceed source %d", samplePeak(boostedStartWAV), samplePeak(startWAV))
	}
	if samplePeak(boostedStopWAV) <= samplePeak(stopWAV) {
		t.Fatalf("expected boosted stop wav peak %d to exceed source %d", samplePeak(boostedStopWAV), samplePeak(stopWAV))
	}
}

func tinyPCM16WAV(samples ...int16) []byte {
	dataSize := len(samples) * 2
	buf := bytes.NewBuffer(make([]byte, 0, 44+dataSize))
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint32(16000))
	_ = binary.Write(buf, binary.LittleEndian, uint32(32000))
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataSize))
	for _, sample := range samples {
		_ = binary.Write(buf, binary.LittleEndian, sample)
	}
	return buf.Bytes()
}

func wavSamples(wav []byte) []int16 {
	if len(wav) < 44 {
		return nil
	}
	data := wav[44:]
	samples := make([]int16, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		samples = append(samples, int16(binary.LittleEndian.Uint16(data[i:i+2])))
	}
	return samples
}

func samplePeak(wav []byte) int {
	peak := 0
	for _, sample := range wavSamples(wav) {
		value := int(sample)
		if value < 0 {
			value = -value
		}
		if value > peak {
			peak = value
		}
	}
	return peak
}
