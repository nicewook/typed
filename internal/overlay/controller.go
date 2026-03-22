package overlay

import "math"

const defaultDotCount = 9

// Controller manages the recording overlay lifecycle.
type Controller interface {
	Show()
	Hide()
	SetLevel(level float64)
	Close() error
}

type smoother struct {
	value   float64
	attack  float64
	release float64
}

func newSmoother(attack, release float64) smoother {
	if attack <= 0 || attack > 1 {
		attack = 0.35
	}
	if release <= 0 || release > 1 {
		release = 0.18
	}
	return smoother{
		attack:  attack,
		release: release,
	}
}

func (s *smoother) Step(target float64) float64 {
	target = clampUnit(target)
	gain := s.release
	if target > s.value {
		gain = s.attack
	}
	s.value += (target - s.value) * gain
	if math.Abs(s.value) < 1e-4 {
		s.value = 0
	}
	return s.value
}

type frameState struct {
	Visible    bool
	DotOffsets []float64
}

type controllerState struct {
	visible   bool
	levels    smoother
	target    float64
	displacer dotDisplacer
}

type dotDisplacer struct {
	count int
}

func newControllerState(dotCount int) controllerState {
	return controllerState{
		levels:    newSmoother(0.62, 0.24),
		displacer: newDotDisplacer(dotCount),
	}
}

func (s *controllerState) Show() {
	s.visible = true
}

func (s *controllerState) Hide() {
	s.visible = false
	s.target = 0
}

func (s *controllerState) SetLevel(level float64) {
	s.target = visualLevel(level)
}

func (s *controllerState) Step() frameState {
	next := s.levels.Step(s.target)
	if !s.visible {
		return frameState{
			Visible:    false,
			DotOffsets: make([]float64, s.displacer.count),
		}
	}
	return frameState{
		Visible:    true,
		DotOffsets: s.displacer.Offsets(next),
	}
}

func newDotDisplacer(count int) dotDisplacer {
	if count <= 0 {
		count = defaultDotCount
	}
	return dotDisplacer{count: count}
}

func (d dotDisplacer) Offsets(level float64) []float64 {
	level = clampUnit(level)
	offsets := make([]float64, d.count)
	center := float64(d.count-1) / 2
	if center == 0 {
		center = 1
	}

	for i := range offsets {
		distance := math.Abs(float64(i)-center) / center
		weight := 0.3 + 0.7*math.Pow(1-distance, 1.8)
		offsets[i] = 3 + level*24*weight
	}

	return offsets
}

func visualLevel(level float64) float64 {
	level = clampUnit(level)
	if level <= 0.015 {
		return 0
	}

	// Gate tiny noise, then boost quiet speech with a concave curve so the
	// overlay reacts to normal speaking levels instead of near-clipping only.
	level = (level - 0.015) / (1 - 0.015)
	level = math.Pow(level, 0.22)
	return clampUnit(level * 1.55)
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	default:
		return v
	}
}
