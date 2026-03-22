package overlay

import "testing"

func TestSmoother_SilenceDecaysTowardRest(t *testing.T) {
	s := newSmoother(0.35, 0.18)

	first := s.Step(1)
	second := s.Step(0)
	third := s.Step(0)

	if first <= 0 {
		t.Fatalf("expected speech to raise smoothed level, got %f", first)
	}
	if second >= first {
		t.Fatalf("expected silence to decay level, got first=%f second=%f", first, second)
	}
	if third >= second {
		t.Fatalf("expected continued decay, got second=%f third=%f", second, third)
	}
	if third <= 0 {
		t.Fatalf("expected decay toward rest, not a snap to zero, got %f", third)
	}
}

func TestSmoother_SpeechRaisesCenterDotsMoreThanEdges(t *testing.T) {
	s := newSmoother(0.35, 0.18)
	level := s.Step(0.9)
	offsets := newDotDisplacer(9).Offsets(level)

	center := offsets[len(offsets)/2]
	edge := offsets[0]
	nearCenter := offsets[len(offsets)/2-1]

	if center <= edge {
		t.Fatalf("expected center dot to move more than edge: center=%f edge=%f", center, edge)
	}
	if nearCenter <= edge {
		t.Fatalf("expected inner dots to move more than edge: nearCenter=%f edge=%f", nearCenter, edge)
	}
}

func TestVisualLevel_BoostsQuietSpeech(t *testing.T) {
	level := visualLevel(0.08)
	if level <= 0.55 {
		t.Fatalf("expected quiet speech to be visually boosted, got %f", level)
	}
}

func TestControllerState_HideKeepsOverlayInvisible(t *testing.T) {
	state := newControllerState(9)
	state.Show()
	state.SetLevel(0.8)
	state.Hide()

	frame := state.Step()

	if frame.Visible {
		t.Fatalf("expected hidden overlay to stay invisible")
	}
	if len(frame.DotOffsets) != 9 {
		t.Fatalf("expected dot count to be preserved, got %d", len(frame.DotOffsets))
	}
}

func TestControllerState_QuietLevelStillMovesDots(t *testing.T) {
	state := newControllerState(9)
	state.Show()
	state.SetLevel(0.08)

	frame := state.Step()
	center := frame.DotOffsets[len(frame.DotOffsets)/2]
	edge := frame.DotOffsets[0]

	if center <= 8 {
		t.Fatalf("expected quiet level to produce visible center motion, got %f", center)
	}
	if edge <= 4 {
		t.Fatalf("expected quiet level to produce visible edge motion, got %f", edge)
	}
}
