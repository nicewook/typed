# typed 고도화: 단축키 토글 + 커서 위치 입력 + 시스템 트레이

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** typed를 시스템 트레이 앱으로 전환하여 오른쪽 Ctrl 키로 녹음을 토글하고, 인식된 텍스트를 현재 커서 위치에 직접 타이핑한다.

**Architecture:** 기존 `internal/audio`, `internal/deepgram`, `internal/display`는 변경 없이 유지. 새 패키지 4개(`input`, `typist`, `hotkey`, `session`)를 리프→루트 순서로 추가하고, `tray` 패키지로 시스템 트레이를 구성한 뒤, `cmd/typed/main.go`를 재작성하여 모두 연결한다.

**Tech Stack:** Go 1.26, `user32.dll` syscall (SendInput, SetWindowsHookExW), `github.com/energye/systray`, `golang.org/x/sys/windows`

---

## File Structure

| File | Responsibility |
|------|---------------|
| `internal/input/sendinput_windows.go` | Windows SendInput API 래퍼 — 유니코드 타이핑, 백스페이스 전송 |
| `internal/input/sendinput_windows_test.go` | SendInput 단위 테스트 (구조체 조립 검증) |
| `internal/typist/typist.go` | `TranscriptRenderer` 구현 — interim/final 텍스트를 커서 위치에 타이핑 |
| `internal/typist/typist_test.go` | mock input 함수로 백스페이스+타이핑 시퀀스 검증 |
| `internal/hotkey/hook_windows.go` | WH_KEYBOARD_LL 글로벌 키보드 훅 — RCtrl 토글 이벤트 채널 |
| `internal/hotkey/hook_windows_test.go` | 디바운스 로직 단위 테스트 |
| `internal/session/manager.go` | 녹음 세션 상태머신 (Idle ↔ Recording ↔ Stopping) |
| `internal/session/manager_test.go` | 상태 전환 mock 테스트 |
| `internal/tray/tray.go` | 시스템 트레이 아이콘/메뉴 |
| `internal/tray/icon_idle.ico` | 회색 마이크 아이콘 (16x16) — `go:embed`용 |
| `internal/tray/icon_recording.ico` | 빨간 마이크 아이콘 (16x16) — `go:embed`용 |
| `cmd/typed/main.go` | **재작성** — 트레이+훅+세션 매니저 연결 |
| `go.mod` | `energye/systray` 추가, `x/sys` direct 승격 |

| `internal/deepgram/handler.go` | **수정** — `OnError` 콜백 + `sync.Once`로 done 이중 close 방지 |
| `internal/tray/sounds.go` | 녹음 시작/중지 소리 재생 (`PlaySound` API) |

기존 파일 변경 없음: `internal/audio/capture.go`, `internal/deepgram/client.go`, `internal/display/console.go`

---

### Task 1: `internal/input` — Windows SendInput 래퍼

**Files:**
- Create: `internal/input/sendinput_windows.go`
- Create: `internal/input/sendinput_windows_test.go`

**Context:** Windows `user32.dll`의 `SendInput` API를 사용하여 유니코드 문자를 활성 창의 커서 위치에 타이핑한다. `KEYEVENTF_UNICODE` 플래그를 사용하면 IME 없이 한글 완성형 문자를 직접 주입할 수 있다.

- [ ] **Step 1: `golang.org/x/sys`를 direct 의존성으로 승격**

```bash
cd C:\Users\nicew\projects\typed && go get golang.org/x/sys/windows
```

Expected: `go.mod`에 `golang.org/x/sys`가 direct 의존성으로 표시

- [ ] **Step 2: 테스트 파일 작성 — `buildKeyInputs` 구조체 조립 검증**

`internal/input/sendinput_windows_test.go`:

```go
package input

import (
	"testing"
	"unsafe"
)

func TestInputStructSize(t *testing.T) {
	// Windows INPUT struct: 40 bytes on amd64, 28 bytes on x86
	got := unsafe.Sizeof(input{})
	if got != expectedInputSize {
		t.Fatalf("sizeof(input) = %d, want %d", got, expectedInputSize)
	}
}

func TestBuildKeyInputs_ASCII(t *testing.T) {
	inputs := buildKeyInputs("A")
	// 'A' = 1 rune → 1 down + 1 up = 2 inputs
	if len(inputs) != 2 {
		t.Fatalf("expected 2 inputs for 'A', got %d", len(inputs))
	}
	// down event
	ki := (*keybdInput)(unsafe.Pointer(&inputs[0].data))
	if ki.wScan != 'A' {
		t.Errorf("expected wScan='A' (0x41), got 0x%X", ki.wScan)
	}
	if ki.dwFlags != keyeventfUnicode {
		t.Errorf("expected dwFlags=KEYEVENTF_UNICODE, got 0x%X", ki.dwFlags)
	}
	// up event
	kiUp := (*keybdInput)(unsafe.Pointer(&inputs[1].data))
	if kiUp.dwFlags != keyeventfUnicode|keyeventfKeyup {
		t.Errorf("expected dwFlags=KEYEVENTF_UNICODE|KEYEVENTF_KEYUP, got 0x%X", kiUp.dwFlags)
	}
}

func TestBuildKeyInputs_Korean(t *testing.T) {
	inputs := buildKeyInputs("한")
	// '한' = U+D55C, BMP → 1 rune → 2 inputs (down+up)
	if len(inputs) != 2 {
		t.Fatalf("expected 2 inputs for '한', got %d", len(inputs))
	}
	ki := (*keybdInput)(unsafe.Pointer(&inputs[0].data))
	if ki.wScan != 0xD55C {
		t.Errorf("expected wScan=0xD55C, got 0x%X", ki.wScan)
	}
}

func TestBuildKeyInputs_MultiRune(t *testing.T) {
	inputs := buildKeyInputs("AB")
	// 2 runes → 4 inputs (2 down+up pairs)
	if len(inputs) != 4 {
		t.Fatalf("expected 4 inputs for 'AB', got %d", len(inputs))
	}
}

func TestBuildKeyInputs_Surrogate(t *testing.T) {
	// U+1F600 (😀) is outside BMP → UTF-16 surrogate pair → 4 inputs
	inputs := buildKeyInputs("😀")
	if len(inputs) != 4 {
		t.Fatalf("expected 4 inputs for emoji (surrogate pair), got %d", len(inputs))
	}
}

func TestBuildKeyInputs_Empty(t *testing.T) {
	inputs := buildKeyInputs("")
	if len(inputs) != 0 {
		t.Fatalf("expected 0 inputs for empty string, got %d", len(inputs))
	}
}

func TestBuildBackspaceInputs(t *testing.T) {
	inputs := buildBackspaceInputs(3)
	// 3 backspaces → 6 inputs (3 down+up pairs)
	if len(inputs) != 6 {
		t.Fatalf("expected 6 inputs for 3 backspaces, got %d", len(inputs))
	}
	ki := (*keybdInput)(unsafe.Pointer(&inputs[0].data))
	if ki.wVk != vkBack {
		t.Errorf("expected wVk=VK_BACK (0x08), got 0x%X", ki.wVk)
	}
}

func TestBuildBackspaceInputs_Zero(t *testing.T) {
	inputs := buildBackspaceInputs(0)
	if len(inputs) != 0 {
		t.Fatalf("expected 0 inputs for 0 backspaces, got %d", len(inputs))
	}
}
```

- [ ] **Step 3: 테스트 실행 — 실패 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/input/ -v -count=1
```

Expected: FAIL — `buildKeyInputs` 등 미정의

- [ ] **Step 4: `sendinput_windows.go` 구현**

`internal/input/sendinput_windows.go`:

```go
package input

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	pSendInput  = user32.NewProc("SendInput")
)

const (
	inputKeyboard      = 1
	keyeventfUnicode   = 0x0004
	keyeventfKeyup     = 0x0002
	vkBack             = 0x08
)

// input is the Windows INPUT structure.
// We only target amd64. Layout: type(4) + pad(4) + union(32) = 40 bytes.
// The union is modeled as a [4]uintptr (4×8=32 bytes on amd64).
// The padding field uses uintptr to force pointer-size alignment of the union.
type input struct {
	inputType uint32
	_pad      uint32     // alignment padding (amd64)
	data      [4]uintptr // union: KEYBDINPUT/MOUSEINPUT/HARDWAREINPUT (32 bytes on amd64)
}

// expectedInputSize validates the struct matches Windows ABI.
const expectedInputSize = 40

// keybdInput is the Windows KEYBDINPUT structure.
type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

func newKeyDown(scan uint16, flags uint32) input {
	var inp input
	inp.inputType = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&inp.data))
	ki.wScan = scan
	ki.dwFlags = flags
	return inp
}

func newKeyUp(scan uint16, flags uint32) input {
	var inp input
	inp.inputType = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&inp.data))
	ki.wScan = scan
	ki.dwFlags = flags | keyeventfKeyup
	return inp
}

func newVKDown(vk uint16) input {
	var inp input
	inp.inputType = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&inp.data))
	ki.wVk = vk
	return inp
}

func newVKUp(vk uint16) input {
	var inp input
	inp.inputType = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&inp.data))
	ki.wVk = vk
	ki.dwFlags = keyeventfKeyup
	return inp
}

// buildKeyInputs converts a string into a slice of INPUT structs using KEYEVENTF_UNICODE.
// BMP characters produce 1 down+up pair; surrogate pairs produce 2 down+up pairs.
func buildKeyInputs(text string) []input {
	runes := []rune(text)
	inputs := make([]input, 0, len(runes)*2)
	for _, r := range runes {
		if r <= 0xFFFF {
			// BMP character
			inputs = append(inputs,
				newKeyDown(uint16(r), keyeventfUnicode),
				newKeyUp(uint16(r), keyeventfUnicode),
			)
		} else {
			// Supplementary character → UTF-16 surrogate pair
			r -= 0x10000
			high := uint16(0xD800 + (r>>10)&0x3FF)
			low := uint16(0xDC00 + r&0x3FF)
			inputs = append(inputs,
				newKeyDown(high, keyeventfUnicode),
				newKeyUp(high, keyeventfUnicode),
				newKeyDown(low, keyeventfUnicode),
				newKeyUp(low, keyeventfUnicode),
			)
		}
	}
	return inputs
}

// buildBackspaceInputs creates n VK_BACK key down+up pairs.
func buildBackspaceInputs(n int) []input {
	inputs := make([]input, 0, n*2)
	for i := 0; i < n; i++ {
		inputs = append(inputs,
			newVKDown(vkBack),
			newVKUp(vkBack),
		)
	}
	return inputs
}

func sendInputs(inputs []input) error {
	if len(inputs) == 0 {
		return nil
	}
	ret, _, err := pSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		uintptr(unsafe.Sizeof(inputs[0])),
	)
	if ret == 0 {
		return fmt.Errorf("SendInput failed: %w", err)
	}
	return nil
}

// TypeText types the given Unicode string at the currently focused cursor position.
func TypeText(text string) error {
	return sendInputs(buildKeyInputs(text))
}

// SendBackspaces sends n backspace key events.
func SendBackspaces(n int) error {
	return sendInputs(buildBackspaceInputs(n))
}
```

- [ ] **Step 5: 테스트 실행 — 통과 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/input/ -v -count=1
```

Expected: PASS — 모든 `buildKeyInputs`, `buildBackspaceInputs` 테스트 통과

- [ ] **Step 6: 커밋**

```bash
cd C:\Users\nicew\projects\typed && git add internal/input/sendinput_windows.go internal/input/sendinput_windows_test.go go.mod go.sum && git commit -m "feat: add internal/input — Windows SendInput Unicode wrapper"
```

---

### Task 2: `internal/typist` — TranscriptRenderer 구현

**Files:**
- Create: `internal/typist/typist.go`
- Create: `internal/typist/typist_test.go`

**Context:** `deepgram.TranscriptRenderer` 인터페이스(`RenderInterim(text)`, `RenderFinal(text)`)를 구현한다. interim 결과가 올 때마다 이전 interim을 백스페이스로 지우고 새 텍스트를 타이핑한다. final 결과가 오면 같은 방식으로 교체하되 `lastInterimLen`을 0으로 리셋한다. 실제 `input.TypeText`/`input.SendBackspaces`는 인터페이스로 주입하여 테스트한다.

- [ ] **Step 1: 테스트 파일 작성**

`internal/typist/typist_test.go`:

```go
package typist

import (
	"testing"
)

// recorder records all typing operations for test verification.
type recorder struct {
	ops []op
}

type op struct {
	kind string // "type" or "backspace"
	text string // for "type"
	n    int    // for "backspace"
}

func (r *recorder) typeText(text string) error {
	r.ops = append(r.ops, op{kind: "type", text: text})
	return nil
}

func (r *recorder) sendBackspaces(n int) error {
	r.ops = append(r.ops, op{kind: "backspace", n: n})
	return nil
}

func TestTypist_RenderInterim_FirstCall(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("안녕")

	if len(rec.ops) != 1 {
		t.Fatalf("expected 1 op, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "type" || rec.ops[0].text != "안녕" {
		t.Errorf("expected type '안녕', got %+v", rec.ops[0])
	}
}

func TestTypist_RenderInterim_ReplacePrevious(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("안녕") // 2 runes
	rec.ops = nil             // reset for second call

	typ.RenderInterim("안녕하세요") // replace: 2 backspaces + type "안녕하세요"

	if len(rec.ops) != 2 {
		t.Fatalf("expected 2 ops, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "backspace" || rec.ops[0].n != 2 {
		t.Errorf("expected 2 backspaces, got %+v", rec.ops[0])
	}
	if rec.ops[1].kind != "type" || rec.ops[1].text != "안녕하세요" {
		t.Errorf("expected type '안녕하세요', got %+v", rec.ops[1])
	}
}

func TestTypist_RenderFinal_AfterInterim(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("안녕") // 2 runes
	rec.ops = nil

	typ.RenderFinal("안녕하세요") // replace: 2 backspaces + type "안녕하세요"

	if len(rec.ops) != 2 {
		t.Fatalf("expected 2 ops, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "backspace" || rec.ops[0].n != 2 {
		t.Errorf("expected 2 backspaces, got %+v", rec.ops[0])
	}
	if rec.ops[1].kind != "type" || rec.ops[1].text != "안녕하세요" {
		t.Errorf("expected type '안녕하세요', got %+v", rec.ops[1])
	}
}

func TestTypist_RenderFinal_ResetsInterimLen(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("abc")
	typ.RenderFinal("abcdef")
	rec.ops = nil

	// Next interim should NOT send backspaces (lastInterimLen was reset)
	typ.RenderInterim("new")
	if len(rec.ops) != 1 {
		t.Fatalf("expected 1 op after final reset, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "type" {
		t.Errorf("expected type op, got %+v", rec.ops[0])
	}
}

func TestTypist_RenderFinal_NoInterimBefore(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderFinal("직접 확정")

	// No backspaces needed, just type
	if len(rec.ops) != 1 {
		t.Fatalf("expected 1 op, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "type" || rec.ops[0].text != "직접 확정" {
		t.Errorf("expected type '직접 확정', got %+v", rec.ops[0])
	}
}

func TestTypist_RenderInterim_EmptyText(t *testing.T) {
	rec := &recorder{}
	typ := New(rec.typeText, rec.sendBackspaces)

	typ.RenderInterim("abc") // 3 runes
	rec.ops = nil

	typ.RenderInterim("") // empty → 3 backspaces, no type
	if len(rec.ops) != 1 {
		t.Fatalf("expected 1 op, got %d: %+v", len(rec.ops), rec.ops)
	}
	if rec.ops[0].kind != "backspace" || rec.ops[0].n != 3 {
		t.Errorf("expected 3 backspaces, got %+v", rec.ops[0])
	}
}
```

- [ ] **Step 2: 테스트 실행 — 실패 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/typist/ -v -count=1
```

Expected: FAIL — `New` 함수 미정의

- [ ] **Step 3: `typist.go` 구현**

`internal/typist/typist.go`:

```go
package typist

import (
	"sync"
	"unicode/utf8"
)

// TypeFunc types text at the current cursor position.
type TypeFunc func(text string) error

// BackspaceFunc sends n backspace key events.
type BackspaceFunc func(n int) error

// Typist implements deepgram.TranscriptRenderer by typing text
// at the currently focused cursor position via injected functions.
type Typist struct {
	mu             sync.Mutex
	lastInterimLen int // rune count of the last interim text
	typeText       TypeFunc
	sendBackspaces BackspaceFunc
}

// New creates a Typist with the given typing functions.
func New(typeText TypeFunc, sendBackspaces BackspaceFunc) *Typist {
	return &Typist{
		typeText:       typeText,
		sendBackspaces: sendBackspaces,
	}
}

// RenderInterim replaces the previous interim text with the new one.
func (t *Typist) RenderInterim(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.lastInterimLen > 0 {
		_ = t.sendBackspaces(t.lastInterimLen)
	}

	runeCount := utf8.RuneCountInString(text)
	if runeCount > 0 {
		_ = t.typeText(text)
	}
	t.lastInterimLen = runeCount
}

// RenderFinal replaces the previous interim text with the final text
// and resets the interim length counter.
func (t *Typist) RenderFinal(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.lastInterimLen > 0 {
		_ = t.sendBackspaces(t.lastInterimLen)
	}

	if utf8.RuneCountInString(text) > 0 {
		_ = t.typeText(text)
	}
	t.lastInterimLen = 0
}
```

- [ ] **Step 4: 테스트 실행 — 통과 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/typist/ -v -count=1
```

Expected: PASS

- [ ] **Step 5: `TranscriptRenderer` 인터페이스 준수 컴파일 타임 체크 추가**

`internal/typist/typist_test.go` 상단에 추가:

```go
import "github.com/nicewook/typed/internal/deepgram"

// Compile-time interface check.
var _ deepgram.TranscriptRenderer = (*Typist)(nil)
```

- [ ] **Step 6: 테스트 재실행 — 통과 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/typist/ -v -count=1
```

Expected: PASS

- [ ] **Step 7: 커밋**

```bash
cd C:\Users\nicew\projects\typed && git add internal/typist/ && git commit -m "feat: add internal/typist — TranscriptRenderer that types at cursor position"
```

---

### Task 3: `internal/hotkey` — 글로벌 키보드 훅

**Files:**
- Create: `internal/hotkey/hook_windows.go`
- Create: `internal/hotkey/hook_windows_test.go`

**Context:** Windows `SetWindowsHookExW(WH_KEYBOARD_LL)` API로 글로벌 저수준 키보드 훅을 설치한다. 오른쪽 Ctrl 키(`VK_RCONTROL=0xA3`) `WM_KEYDOWN` 이벤트를 감지하여 채널로 전송한다. 훅 콜백은 OS 메시지 루프 스레드에서 실행되어야 하므로 `runtime.LockOSThread()`가 필수다. 300ms 디바운스로 연타 방지.

- [ ] **Step 1: 디바운스 로직 테스트 작성**

`internal/hotkey/hook_windows_test.go`:

```go
package hotkey

import (
	"testing"
	"time"
)

func TestDebouncer_FirstCallAllowed(t *testing.T) {
	d := newDebouncer(300 * time.Millisecond)
	if !d.allow() {
		t.Error("expected first call to be allowed")
	}
}

func TestDebouncer_RapidCallBlocked(t *testing.T) {
	d := newDebouncer(300 * time.Millisecond)
	d.allow() // first call
	if d.allow() {
		t.Error("expected rapid second call to be blocked")
	}
}

func TestDebouncer_AfterCooldown(t *testing.T) {
	d := newDebouncer(50 * time.Millisecond)
	d.allow()
	time.Sleep(60 * time.Millisecond)
	if !d.allow() {
		t.Error("expected call after cooldown to be allowed")
	}
}
```

- [ ] **Step 2: 테스트 실행 — 실패 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/hotkey/ -v -count=1
```

Expected: FAIL — `newDebouncer` 미정의

- [ ] **Step 3: `hook_windows.go` 구현**

`internal/hotkey/hook_windows.go`:

```go
package hotkey

import (
	"context"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	pSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	pCallNextHookEx      = user32.NewProc("CallNextHookEx")
	pUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	pGetMessageW         = user32.NewProc("GetMessageW")
	pPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
)

const (
	whKeyboardLL = 13
	wmKeydown    = 0x0100
	wmQuit       = 0x0012
	vkRControl   = 0xA3
)

// kbdllHookStruct mirrors the Windows KBDLLHOOKSTRUCT.
type kbdllHookStruct struct {
	vkCode      uint32
	scanCode    uint32
	flags       uint32
	time        uint32
	dwExtraInfo uintptr
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      [2]int32
}

// debouncer prevents rapid-fire toggle events.
type debouncer struct {
	mu       sync.Mutex
	interval time.Duration
	lastTime time.Time
}

func newDebouncer(interval time.Duration) *debouncer {
	return &debouncer{interval: interval}
}

func (d *debouncer) allow() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	if now.Sub(d.lastTime) < d.interval {
		return false
	}
	d.lastTime = now
	return true
}

// toggleCh and deb are package-level so the callback can access them.
var (
	toggleCh chan struct{}
	deb      *debouncer
)

// hookCallback is the LowLevelKeyboardProc callback.
func hookCallback(nCode int32, wParam uintptr, lParam uintptr) uintptr {
	if nCode >= 0 && wParam == wmKeydown {
		kb := (*kbdllHookStruct)(unsafe.Pointer(lParam))
		if kb.vkCode == vkRControl {
			if deb.allow() {
				select {
				case toggleCh <- struct{}{}:
				default:
				}
			}
		}
	}
	ret, _, _ := pCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}

// Start installs a global low-level keyboard hook and returns a channel
// that receives an event each time right Ctrl is pressed (with 300ms debounce).
// The hook runs until ctx is cancelled.
func Start(ctx context.Context) (<-chan struct{}, error) {
	toggleCh = make(chan struct{}, 1)
	deb = newDebouncer(300 * time.Millisecond)

	errCh := make(chan error, 1)
	readyCh := make(chan uint32, 1) // receives thread ID when ready

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		cb := windows.NewCallback(hookCallback)
		hook, _, err := pSetWindowsHookExW.Call(
			whKeyboardLL,
			cb,
			0,
			0,
		)
		if hook == 0 {
			errCh <- err
			return
		}

		// Get current thread ID for PostThreadMessage later
		tid := windows.GetCurrentThreadId()
		readyCh <- tid
		close(errCh)

		// Message pump
		var m msg
		for {
			ret, _, _ := pGetMessageW.Call(
				uintptr(unsafe.Pointer(&m)),
				0, 0, 0,
			)
			if ret == 0 || int32(ret) == -1 {
				break
			}
		}

		pUnhookWindowsHookEx.Call(hook)
	}()

	// Wait for hook installation
	select {
	case err := <-errCh:
		if err != nil {
			return nil, err
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	tid := <-readyCh

	// Monitor context cancellation → post WM_QUIT to break message pump
	go func() {
		<-ctx.Done()
		pPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}()

	return toggleCh, nil
}
```

- [ ] **Step 4: 테스트 실행 — 통과 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/hotkey/ -v -count=1
```

Expected: PASS — 디바운스 테스트 3개 통과

- [ ] **Step 5: 커밋**

```bash
cd C:\Users\nicew\projects\typed && git add internal/hotkey/ && git commit -m "feat: add internal/hotkey — global RCtrl keyboard hook with debounce"
```

---

### Task 4: `internal/session` — 녹음 세션 상태머신

**Files:**
- Create: `internal/session/manager.go`
- Create: `internal/session/manager_test.go`

**Context:** 현재 `cmd/typed/main.go`의 `run()` 로직을 세션 단위로 리팩터링한다. `Manager`는 `Toggle()`로 `Idle ↔ Recording ↔ Stopping` 상태를 전환한다. 기존 `audio.Capture`, `deepgram.Client`는 세션마다 새로 생성하며, `drainToWriter`와 `finalizeWithTimeout` 함수를 이 패키지로 이동한다.

- [ ] **Step 1: 상태 타입과 기본 테스트 작성**

`internal/session/manager_test.go`:

```go
package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestNewManager_InitialState(t *testing.T) {
	var stateChanges []State
	var mu sync.Mutex

	m := NewManager(nil, func(s State) {
		mu.Lock()
		stateChanges = append(stateChanges, s)
		mu.Unlock()
	}, nil)

	if m.State() != Idle {
		t.Errorf("expected initial state Idle, got %v", m.State())
	}
}

func TestState_String(t *testing.T) {
	tests := []struct {
		state State
		want  string
	}{
		{Idle, "Idle"},
		{Recording, "Recording"},
		{Stopping, "Stopping"},
	}
	for _, tt := range tests {
		if got := tt.state.String(); got != tt.want {
			t.Errorf("State(%d).String() = %q, want %q", tt.state, got, tt.want)
		}
	}
}

func TestManager_Toggle_IdleToRecording(t *testing.T) {
	var stateChanges []State
	var mu sync.Mutex

	startCalled := false
	m := NewManager(nil, func(s State) {
		mu.Lock()
		stateChanges = append(stateChanges, s)
		mu.Unlock()
	}, nil)

	// Inject a mock start function
	m.startSession = func(ctx context.Context) error {
		startCalled = true
		// Simulate a running session by blocking until context is done
		<-ctx.Done()
		return nil
	}

	ctx := context.Background()
	err := m.Toggle(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Give goroutine time to start
	time.Sleep(50 * time.Millisecond)

	if !startCalled {
		t.Error("expected startSession to be called")
	}
	if m.State() != Recording {
		t.Errorf("expected Recording state, got %v", m.State())
	}
}

func TestManager_Toggle_RecordingToIdle(t *testing.T) {
	var stateChanges []State
	var mu sync.Mutex

	m := NewManager(nil, func(s State) {
		mu.Lock()
		stateChanges = append(stateChanges, s)
		mu.Unlock()
	}, nil)

	sessionCtx, sessionCancel := context.WithCancel(context.Background())
	m.startSession = func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	}
	m.stopSession = func() {
		sessionCancel()
	}

	// Start recording
	ctx := context.Background()
	_ = m.Toggle(ctx)
	time.Sleep(50 * time.Millisecond)

	// Stop recording
	err := m.Toggle(ctx)
	if err != nil {
		t.Fatalf("unexpected error stopping: %v", err)
	}

	time.Sleep(50 * time.Millisecond)
	_ = sessionCtx // suppress unused warning

	if m.State() != Idle {
		t.Errorf("expected Idle state after stop, got %v", m.State())
	}
}

func TestManager_Toggle_WhileStopping(t *testing.T) {
	m := NewManager(nil, func(s State) {}, nil)
	m.setState(Stopping)

	err := m.Toggle(context.Background())
	if err != ErrBusy {
		t.Errorf("expected ErrBusy, got %v", err)
	}
}

// --- drainToWriter tests (moved from cmd/typed/main_test.go) ---

type mockWriter struct {
	mu       sync.Mutex
	chunks   [][]byte
	writeErr error
}

func (m *mockWriter) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.writeErr != nil {
		return 0, m.writeErr
	}
	cp := make([]byte, len(p))
	copy(cp, p)
	m.chunks = append(m.chunks, cp)
	return len(p), nil
}

func TestDrainToWriter_WritesAllChunks(t *testing.T) {
	w := &mockWriter{}
	ch := make(chan []byte, 3)
	ch <- []byte("chunk1")
	ch <- []byte("chunk2")
	ch <- []byte("chunk3")
	close(ch)

	err := drainToWriter(context.Background(), ch, w)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.chunks) != 3 {
		t.Fatalf("expected 3 chunks, got %d", len(w.chunks))
	}
}

func TestDrainToWriter_ContextCancel(t *testing.T) {
	w := &mockWriter{}
	ch := make(chan []byte)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := drainToWriter(ctx, ch, w)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

// --- finalizeWithTimeout tests (moved from cmd/typed/main_test.go) ---

type mockFinalizer struct {
	finalizeCalled bool
	finalizeDelay  time.Duration
}

func (m *mockFinalizer) Finalize() error {
	if m.finalizeDelay > 0 {
		time.Sleep(m.finalizeDelay)
	}
	m.finalizeCalled = true
	return nil
}

func TestFinalizeWithTimeout_Completes(t *testing.T) {
	f := &mockFinalizer{}
	done := make(chan struct{})
	close(done)

	start := time.Now()
	finalizeWithTimeout(f, done, 2*time.Second)
	if time.Since(start) > 500*time.Millisecond {
		t.Error("expected fast return")
	}
}

func TestFinalizeWithTimeout_TimesOut(t *testing.T) {
	f := &mockFinalizer{finalizeDelay: 10 * time.Second}
	done := make(chan struct{})

	timeout := 100 * time.Millisecond
	start := time.Now()
	finalizeWithTimeout(f, done, timeout)
	elapsed := time.Since(start)
	if elapsed < timeout || elapsed > 2*time.Second {
		t.Errorf("expected timeout around %v, got %v", timeout, elapsed)
	}
}
```

- [ ] **Step 2: 테스트 실행 — 실패 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/session/ -v -count=1
```

Expected: FAIL — 패키지 미존재

- [ ] **Step 3: `internal/deepgram/handler.go` 수정 — `OnError` 콜백 + `sync.Once`로 done 이중 close 방지**

`Handler` 구조체에 `OnError func()` 필드와 `closeOnce sync.Once`를 추가한다.

`internal/deepgram/handler.go` 수정:

```go
// Handler implements the Deepgram LiveMessageCallback interface.
type Handler struct {
	BaseHandler
	renderer  TranscriptRenderer
	errWriter io.Writer
	done      chan struct{}
	closeOnce sync.Once // prevents double-close panic on done channel
	OnError   func()    // optional: called on Deepgram error for session cancellation
}
```

`Close` 메서드 수정 (sync.Once로 이중 close 방지):

```go
func (h *Handler) Close(_ *msginterfaces.CloseResponse) error {
	fmt.Fprintf(h.errWriter, "[disconnected] Deepgram WebSocket closed\n")
	h.closeOnce.Do(func() { close(h.done) })
	return nil
}
```

`Error` 메서드 수정:

```go
func (h *Handler) Error(er *msginterfaces.ErrorResponse) error {
	fmt.Fprintf(h.errWriter, "[error] Deepgram: %s\n", er.ErrMsg)
	if h.OnError != nil {
		h.OnError()
	}
	return nil
}
```

> **Note:** `import "sync"` 추가 필요. 기존 `handler_test.go`의 `TestHandler_Close_SignalsDone` 테스트는 그대로 통과한다.

- [ ] **Step 4: `manager.go` 구현**

`internal/session/manager.go`:

```go
package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/nicewook/typed/internal/audio"
	"github.com/nicewook/typed/internal/deepgram"
)

// State represents the session state.
type State int

const (
	Idle      State = iota
	Recording
	Stopping
)

func (s State) String() string {
	switch s {
	case Idle:
		return "Idle"
	case Recording:
		return "Recording"
	case Stopping:
		return "Stopping"
	default:
		return fmt.Sprintf("State(%d)", s)
	}
}

// ErrBusy is returned when Toggle is called during a state transition.
var ErrBusy = errors.New("session is busy (stopping)")

// Manager manages recording session lifecycle.
type Manager struct {
	mu            sync.Mutex
	state         State
	renderer      deepgram.TranscriptRenderer
	onStateChange func(State)
	onError       func(error) // called when session ends with error (for user notification)
	cancelSession context.CancelFunc

	// Overridable for testing
	startSession func(ctx context.Context) error
	stopSession  func()
}

// NewManager creates a Manager. renderer is used for transcription output.
// onStateChange is called on every state transition.
func NewManager(renderer deepgram.TranscriptRenderer, onStateChange func(State), onError func(error)) *Manager {
	m := &Manager{
		state:         Idle,
		renderer:      renderer,
		onStateChange: onStateChange,
		onError:       onError,
	}
	m.startSession = m.defaultStartSession
	m.stopSession = m.defaultStopSession
	return m
}

// State returns the current session state.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

func (m *Manager) setState(s State) {
	m.state = s
	if m.onStateChange != nil {
		m.onStateChange(s)
	}
}

// Toggle starts or stops recording based on the current state.
func (m *Manager) Toggle(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	switch m.state {
	case Idle:
		sessionCtx, cancel := context.WithCancel(ctx)
		m.cancelSession = cancel
		m.setState(Recording)

		go func() {
			err := m.startSession(sessionCtx)

			m.mu.Lock()
			m.setState(Idle)
			m.mu.Unlock()

			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("[session error] %v", err)
				if m.onError != nil {
					m.onError(err)
				}
			}
		}()

		return nil

	case Recording:
		m.setState(Stopping)
		go func() {
			m.stopSession()
		}()
		return nil

	case Stopping:
		return ErrBusy

	default:
		return fmt.Errorf("unknown state: %v", m.state)
	}
}

// Shutdown stops any active session.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	if m.cancelSession != nil {
		m.cancelSession()
	}
	m.mu.Unlock()
}

func (m *Manager) defaultStartSession(ctx context.Context) error {
	// 1. Create a cancellable context so Deepgram errors can stop the session
	sessionCtx, sessionCancel := context.WithCancel(ctx)
	defer sessionCancel()

	// 2. Deepgram handler with error callback to cancel session
	handler := deepgram.NewHandler(m.renderer, os.Stderr)
	handler.OnError = func() {
		log.Println("[session] Deepgram error → stopping session")
		sessionCancel()
	}

	// 3. Deepgram client
	dgClient, err := deepgram.NewClient(context.Background(), handler)
	if err != nil {
		return fmt.Errorf("deepgram client: %w", err)
	}
	defer dgClient.Finish()

	// 4. Connect
	if !dgClient.Connect() {
		return fmt.Errorf("failed to connect to Deepgram")
	}

	// 5. Audio channel
	audioCh := make(chan []byte, 64)

	// 6. Microphone capture
	mic, err := audio.NewCapture()
	if err != nil {
		return fmt.Errorf("audio capture: %w", err)
	}
	defer mic.Close()

	// 7. errgroup goroutine management
	g, egCtx := errgroup.WithContext(sessionCtx)

	g.Go(func() error {
		defer close(audioCh)
		return mic.StreamTo(egCtx, audioCh)
	})

	g.Go(func() error {
		return drainToWriter(egCtx, audioCh, dgClient)
	})

	// 7. Wait
	if err := g.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "[error] %v\n", err)
	}

	// 8. Log dropped frames
	if dropped := mic.DroppedFrames(); dropped > 0 {
		fmt.Fprintf(os.Stderr, "[warning] dropped %d audio frames\n", dropped)
	}

	// 9. Finalize
	finalizeWithTimeout(dgClient, handler.Done(), 2*time.Second)

	return nil
}

func (m *Manager) defaultStopSession() {
	if m.cancelSession != nil {
		m.cancelSession()
	}
}

// drainToWriter reads audio chunks from audioCh and writes them to w.
func drainToWriter(ctx context.Context, audioCh <-chan []byte, w io.Writer) error {
	for {
		select {
		case chunk, ok := <-audioCh:
			if !ok {
				return nil
			}
			if _, err := w.Write(chunk); err != nil {
				return fmt.Errorf("websocket write: %w", err)
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// finalizer is an interface for types that support Finalize.
type finalizer interface {
	Finalize() error
}

// finalizeWithTimeout calls f.Finalize() and waits for done to close.
func finalizeWithTimeout(f finalizer, done <-chan struct{}, timeout time.Duration) {
	ch := make(chan struct{})
	go func() {
		f.Finalize()
		<-done
		close(ch)
	}()
	select {
	case <-ch:
	case <-time.After(timeout):
		fmt.Fprintln(os.Stderr, "[warning] finalize timeout, proceeding with shutdown")
	}
}
```

- [ ] **Step 5: 테스트 실행 — 통과 확인**

```bash
cd C:\Users\nicew\projects\typed && go test ./internal/session/ -v -count=1
```

Expected: PASS

- [ ] **Step 6: 커밋**

```bash
cd C:\Users\nicew\projects\typed && git add internal/session/ internal/deepgram/handler.go && git commit -m "feat: add internal/session — recording session state machine with error-driven shutdown"
```

---

### Task 5: `internal/tray` — 시스템 트레이 + 아이콘

**Files:**
- Create: `internal/tray/tray.go`
- Create: `internal/tray/icon_idle.ico`
- Create: `internal/tray/icon_recording.ico`

**Context:** `github.com/energye/systray`를 사용하여 시스템 트레이 아이콘과 메뉴를 구성한다. 상태 변경 콜백으로 아이콘과 메뉴 텍스트를 업데이트한다. 아이콘은 `go:embed`로 바이너리에 임베딩한다. `go:embed`는 `..` 경로를 허용하지 않으므로, 아이콘 파일은 `internal/tray/` 디렉토리에 배치한다.

- [ ] **Step 1: `energye/systray` 의존성 추가**

```bash
cd C:\Users\nicew\projects\typed && go get github.com/energye/systray
```

Expected: `go.mod`에 `github.com/energye/systray` 추가

- [ ] **Step 2: ICO 아이콘 파일 생성**

최소한의 플레이스홀더 ICO 파일을 생성한다. `go:embed` 제약으로 `internal/tray/` 디렉토리에 배치.

`internal/tray/icon_idle.ico`: 회색 마이크 아이콘 (1x1 플레이스홀더)
`internal/tray/icon_recording.ico`: 빨간 마이크 아이콘 (1x1 플레이스홀더)

> **Note:** 실제 아이콘은 별도 도구(ImageMagick, 웹 도구 등)로 나중에 교체. 아래에서 플레이스홀더 생성 프로그램을 포함한다.

```bash
cd C:\Users\nicew\projects\typed && cat > /tmp/gen_ico.go << 'GOEOF'
package main

import "os"

// Minimal 1x1 ICO file (gray for idle, red for recording)
func writeICO(path string, r, g, b byte) {
	// ICO header (6 bytes) + directory entry (16 bytes) + BMP header (40 bytes) + pixel data (8 bytes)
	ico := []byte{
		0x00, 0x00, // reserved
		0x01, 0x00, // type: icon
		0x01, 0x00, // count: 1
		// directory entry
		0x01,       // width: 1
		0x01,       // height: 1
		0x00,       // color count
		0x00,       // reserved
		0x01, 0x00, // color planes
		0x20, 0x00, // bits per pixel: 32
		0x28, 0x00, 0x00, 0x00, // size of image data: 40+8=48
		0x16, 0x00, 0x00, 0x00, // offset: 22
		// BITMAPINFOHEADER (40 bytes)
		0x28, 0x00, 0x00, 0x00, // header size: 40
		0x01, 0x00, 0x00, 0x00, // width: 1
		0x02, 0x00, 0x00, 0x00, // height: 2 (XOR + AND)
		0x01, 0x00, // planes: 1
		0x20, 0x00, // bpp: 32
		0x00, 0x00, 0x00, 0x00, // compression: none
		0x08, 0x00, 0x00, 0x00, // image size: 8
		0x00, 0x00, 0x00, 0x00, // x ppm
		0x00, 0x00, 0x00, 0x00, // y ppm
		0x00, 0x00, 0x00, 0x00, // colors used
		0x00, 0x00, 0x00, 0x00, // important colors
		// pixel data (BGRA)
		b, g, r, 0xFF, // XOR mask
		0x00, 0x00, 0x00, 0x00, // AND mask
	}
	os.WriteFile(path, ico, 0644)
}

func main() {
	writeICO(os.Args[1], 0x80, 0x80, 0x80) // gray
	writeICO(os.Args[2], 0xFF, 0x00, 0x00) // red
}
GOEOF
go run /tmp/gen_ico.go internal/tray/icon_idle.ico internal/tray/icon_recording.ico
```

Expected: `internal/tray/icon_idle.ico`, `internal/tray/icon_recording.ico` 파일 생성

- [ ] **Step 3: `tray.go` 구현**

`internal/tray/tray.go`:

```go
package tray

import (
	_ "embed"

	"github.com/energye/systray"
)

//go:embed icon_idle.ico
var iconIdle []byte

//go:embed icon_recording.ico
var iconRecording []byte

// current holds the singleton tray instance for state updates.
var current *Tray

// Tray manages the system tray icon and menu.
type Tray struct {
	menuToggle *systray.MenuItem
	menuQuit   *systray.MenuItem
	onToggle   func()
	onQuit     func()
}

// Config holds callbacks for tray events.
type Config struct {
	OnToggle func() // called when user clicks toggle menu item
	OnQuit   func() // called when user clicks quit menu item
	OnReady  func() // called after tray is initialized (e.g., first-run notification)
}

// Run starts the system tray. Blocks until quit.
// Call from main goroutine.
func Run(cfg Config) {
	var t Tray
	t.onToggle = cfg.OnToggle
	t.onQuit = cfg.OnQuit
	current = &t

	systray.Run(func() {
		systray.SetIcon(iconIdle)
		systray.SetTitle("typed")
		systray.SetTooltip("typed — 음성인식 (오른쪽 Ctrl로 토글)")

		t.menuToggle = systray.AddMenuItem("녹음 시작", "RCtrl 키로도 토글 가능")
		t.menuQuit = systray.AddMenuItem("종료", "앱을 종료합니다")

		if cfg.OnReady != nil {
			cfg.OnReady()
		}

		go func() {
			for {
				select {
				case <-t.menuToggle.ClickedCh:
					if t.onToggle != nil {
						t.onToggle()
					}
				case <-t.menuQuit.ClickedCh:
					if t.onQuit != nil {
						t.onQuit()
					}
					systray.Quit()
					return
				}
			}
		}()
	}, func() {
		// onExit — cleanup if needed
	})
}

// SetRecording updates the tray icon, tooltip, and menu text for recording state.
func SetRecording() {
	systray.SetIcon(iconRecording)
	systray.SetTooltip("typed — 녹음 중...")
	if current != nil && current.menuToggle != nil {
		current.menuToggle.SetTitle("녹음 중지")
	}
}

// SetIdle updates the tray icon, tooltip, and menu text for idle state.
func SetIdle() {
	systray.SetIcon(iconIdle)
	systray.SetTooltip("typed — 음성인식 (오른쪽 Ctrl로 토글)")
	if current != nil && current.menuToggle != nil {
		current.menuToggle.SetTitle("녹음 시작")
	}
}
```

- [ ] **Step 4: 빌드 확인**

```bash
cd C:\Users\nicew\projects\typed && go build ./internal/tray/
```

Expected: 빌드 성공 (경고 없음)

- [ ] **Step 5: `internal/tray/sounds.go` — 녹음 시작/중지 소리 재생**

`internal/tray/sounds.go`:

```go
package tray

import (
	"golang.org/x/sys/windows"
)

var (
	winmm       = windows.NewLazySystemDLL("winmm.dll")
	pPlaySound  = winmm.NewProc("PlaySoundW")
)

const (
	sndAsync  = 0x0001
	sndAlias  = 0x00010000
)

// PlayStartSound plays the Windows "Device Connect" sound asynchronously.
func PlayStartSound() {
	// SystemAsterisk is a short, non-intrusive notification sound
	name, _ := windows.UTF16PtrFromString("SystemAsterisk")
	pPlaySound.Call(uintptr(unsafe.Pointer(name)), 0, sndAlias|sndAsync)
}

// PlayStopSound plays the Windows "Device Disconnect" sound asynchronously.
func PlayStopSound() {
	name, _ := windows.UTF16PtrFromString("SystemExclamation")
	pPlaySound.Call(uintptr(unsafe.Pointer(name)), 0, sndAlias|sndAsync)
}
```

> **Note:** `import "unsafe"` 추가 필요.

- [ ] **Step 6: `tray.go`에 알림 함수 추가**

`internal/tray/tray.go`에 아래 함수 추가:

```go
// ShowNotification displays a system tray balloon notification.
func ShowNotification(title, message string) {
	systray.ShowNotification(title, message)
}
```

- [ ] **Step 7: 빌드 확인**

```bash
cd C:\Users\nicew\projects\typed && go build ./internal/tray/
```

Expected: 빌드 성공

- [ ] **Step 8: 커밋**

```bash
cd C:\Users\nicew\projects\typed && git add internal/tray/ go.mod go.sum && git commit -m "feat: add internal/tray — system tray with icons, sounds, and notifications"
```

---

### Task 6: `cmd/typed/main.go` 재작성

**Files:**
- Modify: `cmd/typed/main.go`

**Context:** 기존 콘솔 앱 `run()` 로직을 제거하고, 시스템 트레이 + 글로벌 키보드 훅 + 세션 매니저를 연결하는 새 진입점으로 재작성한다. `drainToWriter`와 `finalizeWithTimeout`은 `internal/session`으로 이동되었으므로 삭제한다. `-debug` 플래그 지원.

- [ ] **Step 1: 테스트 업데이트 — 기존 `drainToWriter`/`finalizeWithTimeout` 테스트 삭제 검토**

기존 `cmd/typed/main_test.go`의 `drainToWriter`, `finalizeWithTimeout` 테스트는 `internal/session/manager_test.go`에서 커버된다. `errMissingAPIKey` 테스트는 유지한다.

`cmd/typed/main_test.go` 재작성:

```go
package main

import (
	"errors"
	"testing"
)

func TestRun_MissingAPIKey(t *testing.T) {
	t.Setenv("DEEPGRAM_API_KEY", "")

	err := validateAPIKey()
	if err == nil {
		t.Fatal("expected error when DEEPGRAM_API_KEY is empty, got nil")
	}
	if !errors.Is(err, errMissingAPIKey) {
		t.Errorf("expected errMissingAPIKey, got: %v", err)
	}
}
```

- [ ] **Step 2: `cmd/typed/main.go` 재작성**

```go
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/nicewook/typed/internal/deepgram"
	"github.com/nicewook/typed/internal/display"
	"github.com/nicewook/typed/internal/hotkey"
	"github.com/nicewook/typed/internal/input"
	"github.com/nicewook/typed/internal/session"
	"github.com/nicewook/typed/internal/tray"
	"github.com/nicewook/typed/internal/typist"
)

var errMissingAPIKey = errors.New("DEEPGRAM_API_KEY environment variable is not set")

// multiRenderer fans out transcription to two renderers (e.g., Typist + Console in debug mode).
type multiRenderer struct {
	primary   deepgram.TranscriptRenderer
	secondary deepgram.TranscriptRenderer
}

func (m *multiRenderer) RenderInterim(text string) {
	m.primary.RenderInterim(text)
	m.secondary.RenderInterim(text)
}

func (m *multiRenderer) RenderFinal(text string) {
	m.primary.RenderFinal(text)
	m.secondary.RenderFinal(text)
}

func validateAPIKey() error {
	if os.Getenv("DEEPGRAM_API_KEY") == "" {
		return errMissingAPIKey
	}
	return nil
}

func setupLogging() (*os.File, error) {
	logDir := filepath.Join(os.Getenv("APPDATA"), "typed")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, err
	}
	logFile, err := os.OpenFile(
		filepath.Join(logDir, "typed.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0644,
	)
	if err != nil {
		return nil, err
	}
	log.SetOutput(logFile)
	return logFile, nil
}

func main() {
	debug := flag.Bool("debug", false, "enable debug mode (console output)")
	flag.Parse()

	// Logging
	if !*debug {
		logFile, err := setupLogging()
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to setup logging: %v\n", err)
			os.Exit(1)
		}
		defer logFile.Close()
	}

	// API key validation
	if err := validateAPIKey(); err != nil {
		log.Printf("error: %v", err)
		if *debug {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
		}
		os.Exit(1)
	}

	// Renderer: Typist for cursor-position typing, optionally with ConsoleRenderer in debug mode
	var renderer deepgram.TranscriptRenderer
	typ := typist.New(input.TypeText, input.SendBackspaces)
	if *debug {
		console := display.NewConsoleRenderer(os.Stdout)
		renderer = &multiRenderer{primary: typ, secondary: console}
	} else {
		renderer = typ
	}

	// Session Manager with sound + notification feedback
	mgr := session.NewManager(renderer, func(s session.State) {
		log.Printf("[state] %v", s)
		switch s {
		case session.Recording:
			tray.SetRecording()
			tray.PlayStartSound()
		case session.Idle:
			tray.SetIdle()
			tray.PlayStopSound()
		}
	}, func(err error) {
		// Notify user of session errors (connection failure, mic unavailable, etc.)
		tray.ShowNotification("typed 오류", err.Error())
	})

	// Global context for shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Hotkey (Ctrl+Alt+R)
	toggleCh, err := hotkey.Start(ctx)
	if err != nil {
		log.Printf("hotkey error: %v", err)
		tray.ShowNotification("typed", "핫키 등록 실패: "+err.Error())
	}

	// Listen for toggle events
	if toggleCh != nil {
		go func() {
			for range toggleCh {
				log.Println("[hotkey] RCtrl toggle")
				if err := mgr.Toggle(ctx); err != nil {
					log.Printf("[toggle error] %v", err)
					tray.ShowNotification("typed", "녹음 전환 실패: "+err.Error())
				}
			}
		}()
	}

	// System tray (blocks)
	tray.Run(tray.Config{
		OnToggle: func() {
			log.Println("[tray] toggle clicked")
			if err := mgr.Toggle(ctx); err != nil {
				log.Printf("[toggle error] %v", err)
				tray.ShowNotification("typed", "녹음 전환 실패: "+err.Error())
			}
		},
		OnQuit: func() {
			log.Println("[tray] quit clicked")
			mgr.Shutdown()
			cancel()
		},
		OnReady: func() {
			// First-run welcome notification
			tray.ShowNotification("typed 실행 중", "오른쪽 Ctrl을 눌러 음성 인식을 시작하세요.")
		},
	})
}
```

- [ ] **Step 3: 테스트 실행**

```bash
cd C:\Users\nicew\projects\typed && go test ./cmd/typed/ -v -count=1
```

Expected: PASS — `TestRun_MissingAPIKey` 통과

- [ ] **Step 4: 전체 빌드 확인**

```bash
cd C:\Users\nicew\projects\typed && go build ./cmd/typed/
```

Expected: 빌드 성공

- [ ] **Step 5: GUI 모드 빌드 확인**

```bash
cd C:\Users\nicew\projects\typed && go build -ldflags "-H windowsgui" -o typed.exe ./cmd/typed/
```

Expected: `typed.exe` 생성 (콘솔 창 없이 실행되는 바이너리)

- [ ] **Step 6: 커밋**

```bash
cd C:\Users\nicew\projects\typed && git add cmd/typed/main.go cmd/typed/main_test.go && git commit -m "feat: rewrite main.go — system tray + hotkey + session manager"
```

---

### Task 7: 전체 테스트 + 정리

**Files:**
- Verify: all files

- [ ] **Step 1: 전체 테스트 실행**

```bash
cd C:\Users\nicew\projects\typed && go test ./... -v -count=1
```

Expected: 모든 패키지 PASS

- [ ] **Step 2: go vet 실행**

```bash
cd C:\Users\nicew\projects\typed && go vet ./...
```

Expected: 경고 없음

- [ ] **Step 3: 불필요한 의존성 정리**

```bash
cd C:\Users\nicew\projects\typed && go mod tidy
```

Expected: `go.mod`/`go.sum` 정리

- [ ] **Step 4: E2E 수동 검증**

1. `go build -ldflags "-H windowsgui" -o typed.exe ./cmd/typed/` 빌드
2. `typed.exe` 실행 → 시스템 트레이에 회색 아이콘 + 환영 토스트 알림 확인
3. 오른쪽 Ctrl → 시작 소리 + 트레이 아이콘 빨간색 변경 + 메뉴 "녹음 중지" 확인
4. 메모장 열기 → 말하기 → 한글 텍스트 자동 입력 확인
5. 오른쪽 Ctrl → 중지 소리 + 아이콘 회색 복귀 + 메뉴 "녹음 시작" 확인
6. 트레이 메뉴 → 종료 → 프로세스 종료 확인
7. (에러 테스트) `DEEPGRAM_API_KEY` 없이 실행 → 에러 알림 확인

- [ ] **Step 5: 최종 커밋**

```bash
cd C:\Users\nicew\projects\typed && go mod tidy && git add go.mod go.sum && git commit -m "chore: tidy go.mod after tray+hotkey integration"
```
