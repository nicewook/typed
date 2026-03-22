# Recording Overlay Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a Windows-only recording overlay that appears at the bottom center during active recording, reacts subtly to live microphone level, and plays bundled start/stop transition sounds.

**Architecture:** Keep overlay UI as a best-effort Windows controller behind a narrow interface, feed it normalized audio levels derived from existing PCM chunks, and wire visibility to existing session state transitions in `cmd/typed/main.go`. Reuse the current tray/session orchestration rather than moving state ownership, and keep overlay/sound failures non-fatal.

**Tech Stack:** Go, Win32 via `golang.org/x/sys/windows`, existing malgo audio capture, existing session/tray wiring, Go test

---

## File Structure

### Existing files to modify

- `cmd/typed/main.go`
  - Construct the overlay/sound collaborators.
  - Wire session state changes to overlay show/hide and dedicated sounds.
- `internal/audio/capture.go`
  - Fan out lightweight level updates from the existing PCM capture callback without affecting the capture stream.
- `internal/audio/capture_test.go`
  - Add tests for level extraction / normalization helpers.
- `internal/session/manager_test.go`
  - Add tests for overlay visibility timing through state transitions and failure isolation using small injected fakes.
- `internal/tray/sounds.go`
  - Replace system sound aliases with bundled WAV playback helpers.

### New files to create

- `internal/audio/level.go`
  - Pure helpers for computing bounded activity levels from PCM16 mono chunks.
- `internal/audio/level_test.go`
  - Unit tests for silence, speech-like samples, clamping, and malformed buffers.
- `internal/overlay/controller.go`
  - Small platform-agnostic interface/types used by `main.go` and tests.
- `internal/overlay/controller_windows.go`
  - Windows overlay implementation: transparent click-through non-activating window, animation loop, show/hide/level methods.
- `internal/overlay/controller_stub.go`
  - Non-Windows no-op implementation if needed to keep package buildable in wider contexts.
- `internal/overlay/controller_test.go`
  - Pure tests for smoothing/state logic that do not require real Win32 painting.
- `internal/tray/start.wav`
  - Bundled start transition sound.
- `internal/tray/stop.wav`
  - Bundled stop transition sound.

## Implementation Notes

- Keep the overlay interface tiny:

```go
type Controller interface {
	Show()
	Hide()
	SetLevel(level float64)
	Close() error
}
```

- Prefer extracting pure math/state helpers away from Win32 code so most logic stays unit-testable.
- Do not let overlay initialization, rendering, or sound playback failures abort recording.
- Stop sound fires only on return to `Idle`, not on entry to `Stopping`.
- The overlay window must be click-through and non-activating.
- Bundle sound assets with `go:embed` in `internal/tray/sounds.go` so playback stays self-contained and does not depend on runtime file paths.

### Task 1: Add Pure Audio Level Extraction

**Files:**
- Create: `internal/audio/level.go`
- Create: `internal/audio/level_test.go`
- Modify: `internal/audio/capture_test.go`

- [ ] **Step 1: Write the failing tests for level extraction**

Add tests that cover:

```go
func TestLevelFromPCM16_SilenceReturnsZero(t *testing.T) {}
func TestLevelFromPCM16_SpeechLikeSamplesReturnsPositiveLevel(t *testing.T) {}
func TestLevelFromPCM16_OddLengthBufferReturnsZero(t *testing.T) {}
func TestLevelFromPCM16_ClampsToUnitRange(t *testing.T) {}
```

- [ ] **Step 2: Run the targeted tests to verify they fail**

Run: `go test ./internal/audio -run "TestLevelFromPCM16|TestTrySend" -count=1`
Expected: FAIL because `LevelFromPCM16` does not exist yet.

- [ ] **Step 3: Implement the minimal level helper**

Add a pure helper in `internal/audio/level.go`:

```go
func LevelFromPCM16(chunk []byte) float64 {
	// Decode little-endian int16 samples, compute a simple average or RMS-like amplitude,
	// normalize to 0..1, and return 0 for malformed/empty buffers.
}
```

Keep it allocation-free and independent from capture plumbing.

- [ ] **Step 4: Add edge-case coverage in existing capture tests**

Extend `internal/audio/capture_test.go` only where it improves confidence around capture-side usage, not to duplicate `level_test.go`.

- [ ] **Step 5: Run the audio tests to verify they pass**

Run: `go test ./internal/audio -count=1`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/audio/level.go internal/audio/level_test.go internal/audio/capture_test.go
git commit -m "feat: add audio level extraction helpers"
```

### Task 2: Feed Audio Levels Out of Capture

**Files:**
- Modify: `internal/audio/capture.go`
- Modify: `internal/audio/capture_test.go`

- [ ] **Step 1: Write the failing test for capture-side level fanout**

Add a focused test around the callback path or extracted helper that proves capture can publish a level without blocking PCM delivery.

Example target shape:

```go
func TestCaptureLevelCallback_DoesNotBlockAudioSend(t *testing.T) {}
```

- [ ] **Step 2: Run the targeted test to verify it fails**

Run: `go test ./internal/audio -run TestCaptureLevelCallback_DoesNotBlockAudioSend -count=1`
Expected: FAIL because capture has no level callback hook yet.

- [ ] **Step 3: Implement the smallest capture API change**

Add an optional callback to `Capture`, for example:

```go
type Capture struct {
	ctx           *malgo.AllocatedContext
	droppedFrames atomic.Int64
	onLevel       func(float64)
}
```

Add a setter or constructor option so callers can register a callback, and invoke it from `onRecvFrames` after computing `LevelFromPCM16(pSample)`.

- [ ] **Step 4: Preserve existing capture behavior**

Ensure the PCM chunk still goes through `trySend` unchanged and the level callback is best-effort:
- nil callback is a no-op
- callback work stays tiny
- no new goroutines unless absolutely necessary

- [ ] **Step 5: Run the audio tests**

Run: `go test ./internal/audio -count=1`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/audio/capture.go internal/audio/capture_test.go
git commit -m "feat: publish capture levels for overlay"
```

### Task 3: Introduce Overlay Package and Testable State Logic

**Files:**
- Create: `internal/overlay/controller.go`
- Create: `internal/overlay/controller_windows.go`
- Create: `internal/overlay/controller_stub.go`
- Create: `internal/overlay/controller_test.go`

- [ ] **Step 1: Write the failing tests for overlay state helpers**

Cover pure behavior that can be tested without a real window:

```go
func TestSmoother_SilenceDecaysTowardRest(t *testing.T) {}
func TestSmoother_SpeechRaisesCenterDotsMoreThanEdges(t *testing.T) {}
func TestControllerState_HideKeepsOverlayInvisible(t *testing.T) {}
```

- [ ] **Step 2: Run the targeted tests to verify they fail**

Run: `go test ./internal/overlay -count=1`
Expected: FAIL because the package/files do not exist yet.

- [ ] **Step 3: Create the interface and pure animation helpers**

In `internal/overlay/controller.go`, define the public interface plus internal structs for:
- smoothed level
- visible/hidden state
- dot displacement generation

Keep Win32 handles and painting code out of these helpers.

- [ ] **Step 4: Implement the Windows controller**

In `internal/overlay/controller_windows.go`:
- create a borderless layered topmost window
- make it click-through and non-activating
- position it near the bottom center of the primary display
- run a short render/update timer
- draw a translucent rounded panel with 8-12 dots
- animate dot offsets from the smoothed level

Do not overbuild settings, DPI abstractions, or theme systems in this task.

- [ ] **Step 5: Add a non-Windows stub if needed**

In `internal/overlay/controller_stub.go`, provide a no-op implementation guarded by build tags so the package remains safe to import where the real overlay is unavailable.

- [ ] **Step 6: Run overlay tests**

Run: `go test ./internal/overlay -count=1`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add internal/overlay/controller.go internal/overlay/controller_windows.go internal/overlay/controller_stub.go internal/overlay/controller_test.go
git commit -m "feat: add recording overlay controller"
```

### Task 4: Replace Generic System Sounds with Bundled WAV Playback

**Files:**
- Modify: `internal/tray/sounds.go`
- Create: `internal/tray/start.wav`
- Create: `internal/tray/stop.wav`

- [ ] **Step 1: Write the failing tests or seam for sound helper behavior**

If direct audio playback is hard to unit test, first extract the path/resource resolution and playback dispatch into a small seam that can be tested.

Possible test targets:

```go
func TestSoundPlayer_UsesBundledStartAsset(t *testing.T) {}
func TestSoundPlayer_UsesBundledStopAsset(t *testing.T) {}
```

- [ ] **Step 2: Run the targeted tests to verify they fail**

Run: `go test ./internal/tray -count=1`
Expected: FAIL because sound helpers only play system aliases today.

- [ ] **Step 3: Implement bundled sound playback**

First add the actual embedded assets:
- `internal/tray/start.wav`
- `internal/tray/stop.wav`

Then update `internal/tray/sounds.go` to embed those files with `go:embed` and play them asynchronously through a Windows API path that keeps distribution self-contained.

Keep the API stable if possible:

```go
func PlayStartSound()
func PlayStopSound()
```

Log failures rather than returning fatal errors into the session path.

- [ ] **Step 4: Add the actual WAV assets**

Place short, understated PCM WAV assets at:
- `internal/tray/start.wav`
- `internal/tray/stop.wav`

These files must exist before the embedded playback code is compiled.

- [ ] **Step 5: Run tray tests**

Run: `go test ./internal/tray -count=1`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/tray/sounds.go internal/tray/start.wav internal/tray/stop.wav
git commit -m "feat: bundle recording transition sounds"
```

### Task 5: Wire Overlay and Sounds into Main Runtime

**Files:**
- Modify: `cmd/typed/main.go`

- [ ] **Step 1: Write the failing integration-oriented tests around wiring**

Add tests that validate the state-driven behavior through seams/fakes instead of real Win32 windows:

```go
func TestRecordingState_ShowsOverlayAndPlaysStartSound(t *testing.T) {}
func TestStoppingState_DoesNotHideOverlayOrPlayStopSound(t *testing.T) {}
func TestIdleState_HidesOverlayAndPlaysStopSound(t *testing.T) {}
func TestOverlayInitFailure_DoesNotBreakToggleFlow(t *testing.T) {}
```

- [ ] **Step 2: Run the targeted tests to verify they fail**

Run: `go test ./cmd/typed -count=1`
Expected: FAIL because `main.go` has no overlay wiring or injectable seams.

- [ ] **Step 3: Add narrow seams for runtime collaborators**

Introduce small package-level vars or tiny constructors in `main.go` for:
- overlay creation
- start sound playback
- stop sound playback

This keeps production behavior unchanged while making the file testable.

- [ ] **Step 4: Instantiate and wire the overlay**

In `main.go`:
- create the overlay controller during startup
- pass the capture level callback to the overlay’s `SetLevel`
- on `Recording`: show overlay and play start sound
- on `Stopping`: keep overlay visible
- on `Idle`: hide overlay and play stop sound
- on shutdown: close the overlay best-effort

- [ ] **Step 5: Ensure failures stay non-fatal**

If overlay creation fails:
- log it
- continue without overlay
- keep sound playback behavior intact

If sound playback fails internally:
- it should only log, not affect state transitions

- [ ] **Step 6: Run main-package tests**

Run: `go test ./cmd/typed -count=1`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add cmd/typed/main.go cmd/typed/main_test.go
git commit -m "feat: wire recording overlay into app lifecycle"
```

### Task 6: Add Session-Level Regression Tests for State Timing

**Files:**
- Modify: `internal/session/manager_test.go`

- [ ] **Step 1: Write failing regression tests for `Recording -> Stopping -> Idle` semantics**

Add tests that verify:
- `Stopping` disables immediate hide behavior
- final transition to `Idle` is where teardown-side UI should happen
- overlay-related failures do not change manager state progression

- [ ] **Step 2: Run the targeted tests to verify they fail**

Run: `go test ./internal/session -run "TestManager_.*(Stopping|Idle|Overlay)" -count=1`
Expected: FAIL until the tests reflect the new wiring seam assumptions.

- [ ] **Step 3: Implement only the necessary test support**

Prefer tiny fakes and callback capture. Do not push overlay knowledge into `session.Manager`; keep these as regression tests around callback ordering and state semantics.

- [ ] **Step 4: Run session tests**

Run: `go test ./internal/session -count=1`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/session/manager_test.go
git commit -m "test: cover overlay-related session state timing"
```

### Task 7: Full Verification and Manual Windows Check

**Files:**
- Modify: `README.md` only if the runtime behavior needs a brief note and only if that note is now user-visible.

- [ ] **Step 1: Run the focused package tests**

Run:
- `go test ./internal/audio -count=1`
- `go test ./internal/overlay -count=1`
- `go test ./internal/tray -count=1`
- `go test ./internal/session -count=1`
- `go test ./cmd/typed -count=1`

Expected: PASS

- [ ] **Step 2: Run the broader project test suite**

Run: `go test ./... -count=1`
Expected: PASS

- [ ] **Step 3: Build the app**

Run: `go build ./cmd/typed`
Expected: PASS

- [ ] **Step 4: Perform manual verification on Windows**

Check:
- RCtrl start shows the overlay at bottom center
- overlay never steals focus from the active typing target
- silent mic input keeps dots calm
- speech produces subtle waveform motion
- stop request keeps overlay visible during `Stopping`
- overlay fades out and stop sound plays only once the app returns to `Idle`
- start/stop sounds feel short and restrained

- [ ] **Step 5: Update docs only if runtime usage changed materially**

If needed, add one short note to `README.md` describing the visual recording indicator and start/stop sounds. Skip this if it would only restate obvious behavior.

- [ ] **Step 6: Commit final verification/docs changes**

```bash
git add README.md
git commit -m "docs: note recording overlay behavior"
```

Only make this commit if a docs change was actually required.
