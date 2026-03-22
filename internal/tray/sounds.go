package tray

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"log"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winmm      = windows.NewLazySystemDLL("winmm.dll")
	pPlaySound = winmm.NewProc("PlaySoundW")
)

const (
	sndNodefault = 0x0002
	sndMemory    = 0x0004
)

type soundKind int

const (
	soundStart soundKind = iota
	soundStop
)

type soundSpec struct {
	name string
	data []byte
}

//go:embed start.wav
var startWAV []byte

//go:embed stop.wav
var stopWAV []byte

var boostedStartWAV = boostPCM16WAV(startWAV, 3.1)
var boostedStopWAV = boostPCM16WAV(stopWAV, 3.6)

var soundDispatch = playSoundMemory
var soundLaunch = func(fn func()) { go fn() }
var soundLogf = log.Printf

func soundSpecFor(kind soundKind) soundSpec {
	switch kind {
	case soundStart:
		return soundSpec{name: "start", data: boostedStartWAV}
	case soundStop:
		return soundSpec{name: "stop", data: boostedStopWAV}
	default:
		return soundSpec{name: "unknown"}
	}
}

// PlayStartSound plays the bundled start.wav clip without blocking the caller.
func PlayStartSound() {
	playSound(soundStart)
}

// PlayStopSound plays the bundled stop.wav clip without blocking the caller.
func PlayStopSound() {
	playSound(soundStop)
}

func playSound(kind soundKind) {
	spec := soundSpecFor(kind)
	if len(spec.data) == 0 {
		soundLogf("[tray] %s sound missing", spec.name)
		return
	}

	dispatch := soundDispatch
	logf := soundLogf
	soundLaunch(func() {
		if err := dispatch(spec.data); err != nil {
			logf("[tray] %s sound failed: %v", spec.name, err)
		}
	})
}

func playSoundMemory(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("empty sound data")
	}

	ret, _, err := pPlaySound.Call(uintptr(unsafe.Pointer(&data[0])), 0, sndMemory|sndNodefault)
	runtime.KeepAlive(data)
	if ret != 0 {
		return nil
	}
	if err != nil && err != windows.ERROR_SUCCESS {
		return err
	}
	return fmt.Errorf("PlaySoundW returned 0")
}

func boostPCM16WAV(src []byte, gain float64) []byte {
	if len(src) < 44 || gain <= 0 {
		return src
	}
	if string(src[0:4]) != "RIFF" || string(src[8:12]) != "WAVE" {
		return src
	}

	dataOffset, bitsPerSample, ok := wavPCM16DataOffset(src)
	if !ok {
		return src
	}
	if bitsPerSample != 16 {
		return src
	}

	out := append([]byte(nil), src...)
	for i := dataOffset; i+1 < len(out); i += 2 {
		sample := int16(binary.LittleEndian.Uint16(out[i : i+2]))
		scaled := int(float64(sample) * gain)
		if scaled > 32767 {
			scaled = 32767
		}
		if scaled < -32768 {
			scaled = -32768
		}
		binary.LittleEndian.PutUint16(out[i:i+2], uint16(int16(scaled)))
	}
	return out
}

func wavPCM16DataOffset(src []byte) (offset int, bitsPerSample uint16, ok bool) {
	for pos := 12; pos+8 <= len(src); {
		chunkID := string(src[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(src[pos+4 : pos+8]))
		chunkStart := pos + 8
		if chunkStart+chunkSize > len(src) {
			return 0, 0, false
		}

		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return 0, 0, false
			}
			audioFormat := binary.LittleEndian.Uint16(src[chunkStart : chunkStart+2])
			bitsPerSample = binary.LittleEndian.Uint16(src[chunkStart+14 : chunkStart+16])
			if audioFormat != 1 {
				return 0, 0, false
			}
		case "data":
			if bitsPerSample == 0 {
				return 0, 0, false
			}
			return chunkStart, bitsPerSample, true
		}

		pos = chunkStart + chunkSize
		if chunkSize%2 == 1 {
			pos++
		}
	}
	return 0, 0, false
}
