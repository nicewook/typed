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

func TestVisualLevel_BoostsQuietSpeech(t *testing.T) {
	level := visualLevel(0.08)
	if level <= 0.55 {
		t.Fatalf("expected quiet speech to be visually boosted, got %f", level)
	}
}

func TestControllerState_HideKeepsOverlayInvisible(t *testing.T) {
	state := newControllerState()
	state.Show()
	state.SetLevel(0.8)
	state.Hide()

	frame := state.Step()

	if frame.Visible {
		t.Fatalf("expected hidden overlay to stay invisible")
	}
	if frame.Level != 0 {
		t.Fatalf("expected hidden frame to carry no level, got %f", frame.Level)
	}
}

func TestControllerState_QuietLevelStillShowsMotion(t *testing.T) {
	state := newControllerState()
	state.Show()
	state.SetLevel(0.08)

	frame := state.Step()

	if !frame.Visible {
		t.Fatalf("expected visible frame after Show")
	}
	if frame.Level <= 0.3 {
		t.Fatalf("expected quiet speech to produce a visible level on the first frame, got %f", frame.Level)
	}
}

func TestControllerState_ClockAdvancesOnlyWhileVisible(t *testing.T) {
	state := newControllerState()
	state.Step()
	state.Show()
	first := state.Step().Time
	second := state.Step().Time

	if first <= 0 || second <= first {
		t.Fatalf("expected the animation clock to advance while visible, got %f then %f", first, second)
	}
}
