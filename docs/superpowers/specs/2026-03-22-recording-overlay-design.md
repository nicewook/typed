# Recording Overlay Design

## Goal

Add a Windows-only recording overlay that appears at the bottom center of the primary display while recording is active. The overlay should be minimal, text-free, and semi-transparent. It should show a row of dots at rest and animate into a subtle waveform only when speech is present. Recording start and stop should also play short, polished transition sounds.

## User Experience

### Visual behavior

- The overlay is hidden while idle.
- Pressing the recording toggle shows a small rectangular overlay near the bottom center of the screen.
- The panel uses a minimal translucent style with no labels or transcript text.
- At rest, the panel shows a row of evenly spaced dots.
- When microphone input contains speech, the dots move vertically in a restrained waveform pattern.
- The overlay remains visible for the full recording session.
- When recording ends, the overlay fades out and disappears.

### Audio behavior

- Recording start plays a short, refined entry sound.
- Recording stop plays a matching exit sound.
- These sounds are non-blocking and should not delay recording state changes.

## Scope

### In scope

- Windows-only bottom-center overlay window
- Text-free dot waveform visualization
- Show/hide behavior tied to session state
- Audio-level-driven animation during active recording
- Dedicated start/stop sounds for overlay transitions
- Automated tests for state wiring and level processing
- Manual verification for placement, animation feel, and perceived sound quality

### Out of scope

- Cross-platform overlay support
- Showing transcript text inside the overlay
- Rich controls, settings UI, or theme customization
- Precise spectral visualization or per-frequency rendering
- User-configurable sound packs or animation tuning in this phase

## Architecture

### Overlay module

Create a new Windows-focused overlay package with a narrow interface:

```go
type Controller interface {
	Show()
	Hide()
	SetLevel(level float64)
	Close() error
}
```

Responsibilities:

- Own the transparent top-level overlay window
- Keep rendering and animation state internal
- Accept normalized audio activity levels from the capture path
- Tolerate failures without affecting recording

The overlay should be treated as best-effort UI. If it fails to initialize or render, recording and transcription must continue normally.

### Session integration

Session state transitions already flow through `cmd/typed/main.go`. Extend that integration so that:

- `Recording` triggers overlay show + start sound
- `Stopping` keeps the overlay visible until the session fully returns to `Idle`
- `Idle` triggers overlay hide + stop sound

This avoids hiding the overlay too early while the session is still draining/finalizing.
The stop sound should play only when the overlay actually disappears on return to `Idle`, not when the user first requests stop and the session enters `Stopping`.

### Audio level path

Microphone PCM already passes through the audio capture path before being written to the Deepgram session. Reuse those chunks to derive a lightweight activity level:

- Compute a simple amplitude measure from the PCM chunk
- Normalize to a bounded `0.0..1.0` range
- Feed the normalized level to the overlay
- Keep this computation lightweight and independent from transcript delivery

The visualization is intentionally approximate. It only needs to distinguish quiet background input from active speech well enough to animate the dots credibly.

## Rendering Design

### Visual structure

- Small rounded rectangle
- Semi-transparent light panel
- Soft border or glow kept subtle
- Roughly 8-12 dots centered horizontally
- No text, icons, or app name
- Window must be click-through and non-activating so it never steals focus or intercepts input from the active app

### Animation

- Idle animation is nearly static, not fully dead
- Speech increases vertical displacement primarily in the center dots
- Edge dots move less than center dots so the row reads as a compact waveform
- Level updates should be smoothed so the animation does not flicker or snap
- Show/hide transitions should be brief and understated

The target feel is restrained and polished, not loud or exaggerated.

## Sound Design

- Replace generic system start/stop aliases with dedicated short sounds bundled with the app
- Sounds should feel understated and premium rather than alert-like
- Playback stays asynchronous
- Failure to play a sound only logs the problem
- Preferred asset format is bundled `.wav` files stored with app-owned assets in the repository/binary packaging flow

Bundling can be done using local assets plus runtime playback through existing Windows audio mechanisms, provided the implementation remains self-contained for distribution.

## Error Handling

- Overlay initialization failure: log and continue without overlay
- Overlay update/render failure after startup: suppress user interruption, log the failure, and avoid crashing the app
- Sound playback failure: log only
- Invalid or noisy level values: clamp or drop them and keep the overlay in a calm resting state

No overlay-related problem should abort a recording session.

## Testing

### Automated

- Session state changes call overlay show/hide at the right times
- `Stopping` does not hide the overlay prematurely
- Audio chunks produce bounded normalized levels
- Silence yields low activity; non-silence yields higher activity
- Overlay failure paths do not fail the session manager or toggle flow

### Manual

- Overlay appears at the bottom center of the primary display
- Overlay does not steal focus or interfere with typing in the active app
- Dot row remains calm during silence and reacts visibly during speech
- Fade in/out feels brief and polished
- Start/stop sounds feel short, refined, and distinct

## Open Implementation Decisions Resolved

- Visual style: minimal semi-transparent panel
- Content: dots only, no text
- Behavior: always visible during recording, waveform moves only with speech
- Sound: entry and exit sounds on toggle transitions

## Planning Notes

The implementation plan should separate work into:

1. Overlay window/controller scaffolding
2. Audio level extraction and smoothing
3. Main/session wiring
4. Dedicated sound asset playback
5. Tests and manual verification
