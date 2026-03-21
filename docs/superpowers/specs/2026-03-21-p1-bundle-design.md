# P1 묶음: hotkey guard + SendInput 배치 + README 업데이트

## P1-1: hotkey Start() 중복 호출 가드

### 문제
`internal/hotkey/hook_windows.go`의 `Start()`가 패키지 레벨 `toggleCh`, `deb`를 매 호출마다 재초기화한다. 중복 호출 시 이전 goroutine/hook이 orphan되어 리소스 누수 발생.

### 해결
`atomic.Bool`로 중복 호출을 방어한다.

### 설계

**변경 파일:** `internal/hotkey/hook_windows.go`

- 패키지 레벨에 `var started atomic.Bool` 추가
- `Start()` 진입 시:
  ```go
  if !started.CompareAndSwap(false, true) {
      return nil, errors.New("hotkey already started")
  }
  ```
- 테스트용 `Reset()` 함수 추가 (런타임 재시작은 미지원):
  ```go
  // Reset is for testing only; runtime restart is not supported.
  func Reset() { started.Store(false) }
  ```

**`sync.Once` 대신 `atomic.Bool`을 선택한 이유:**
- `sync.Once`는 한번 실행되면 리셋 불가 → 테스트 격리 불가
- `atomic.Bool`은 `Reset()`으로 상태 초기화 가능
- 에러 반환이 가능 (sync.Once.Do는 반환값 없음)

### 영향 범위
- `internal/hotkey/hook_windows.go` 1개 파일
- `main.go`는 변경 없음 — 이미 Start() 한 번만 호출

---

## P1-2: SendInput 배치 + typist 인터페이스 변경

### 문제
`typist.RenderInterim()`에서 `SendBackspaces()` + `TypeText()` 두 번의 `SendInput` syscall이 발생한다. 두 호출 사이에 다른 프로세스의 키 이벤트가 끼어들면 커서 위치가 틀어질 수 있다.

### 해결
`input` 패키지에 배치 함수를 추가하고, `typist`의 인터페이스를 단일 함수로 교체한다.

### 설계

#### 1. `internal/input/sendinput_windows.go` — 배치 함수 추가

```go
// TypeTextWithBackspaces sends backspaces followed by text in a single SendInput call.
func TypeTextWithBackspaces(backspaces int, text string) error {
    var inputs []input
    if backspaces > 0 {
        inputs = append(inputs, buildBackspaceInputs(backspaces)...)
    }
    if text != "" {
        inputs = append(inputs, buildKeyInputs(text)...)
    }
    return sendInputs(inputs)
}
```

- `backspaces == 0 && text == ""` → `sendInputs(nil)` → early return, `nil` 에러 (no-op)
- 기존 `TypeText`, `SendBackspaces`는 유지 (단독 사용 가능성 보존)

#### 2. `internal/typist/typist.go` — 인터페이스 교체

기존:
```go
type TypeFunc = func(text string) error
type BackspaceFunc = func(n int) error

type Typist struct {
    mu             sync.Mutex
    lastInterimLen int
    typeText       TypeFunc
    sendBackspaces BackspaceFunc
}

func New(typeText TypeFunc, sendBackspaces BackspaceFunc) *Typist
```

변경:
```go
type RenderFunc func(backspaces int, text string) error

type Typist struct {
    mu             sync.Mutex
    lastInterimLen int
    renderFn       RenderFunc
}

func New(renderFn RenderFunc) *Typist
```

`RenderInterim`/`RenderFinal` 내부:
```go
// 기존: 두 번 호출
// t.sendBackspaces(t.lastInterimLen)
// t.typeText(text)

// 변경: 한 번 호출
if err := t.renderFn(t.lastInterimLen, text); err != nil {
    log.Printf("[typist] render error: %v", err)
}
```

#### 3. `internal/typist/typist_test.go` — mock 교체

기존 `recorder`의 `typeText`/`sendBackspaces` 두 메서드를 단일 함수 mock으로 교체:

```go
type op struct {
    backspaces int
    text       string
}

type recorder struct {
    ops []op
}

func (r *recorder) render(backspaces int, text string) error {
    r.ops = append(r.ops, op{backspaces: backspaces, text: text})
    return nil
}
```

기존 6개 테스트 케이스 로직은 동일, 검증 대상만 변경.

#### 4. `cmd/typed/main.go` — 주입 변경

```go
// 기존
typ := typist.New(input.TypeText, input.SendBackspaces)

// 변경
typ := typist.New(input.TypeTextWithBackspaces)
```

### 영향 범위
- `internal/input/sendinput_windows.go` — 함수 1개 추가
- `internal/typist/typist.go` — 타입 + 생성자 + 메서드 변경
- `internal/typist/typist_test.go` — mock + 검증 로직 변경
- `cmd/typed/main.go` — `typist.New()` 호출 1줄 변경

---

## P1-3: README 업데이트

### 문제
README.md가 Phase 1 콘솔 앱 기준으로 작성되어 현재 동작 방식(시스템 트레이, RCtrl 핫키, GUI 빌드 플래그, 로그 경로)이 전혀 반영되어 있지 않다.

### 해결
현재 Phase 2 시스템 트레이 앱 기준으로 전면 업데이트.

### 변경 내용

1. **제목**: "시스템 트레이 기반 윈도우 실시간 한국어 음성인식(STT) 앱"
2. **빌드 명령**:
   - 디버그: `go build -o typed.exe ./cmd/typed/`
   - GUI 배포: `go build -ldflags "-H windowsgui" -o typed.exe ./cmd/typed/`
3. **사용법**:
   - 실행 → 시스템 트레이 아이콘 표시
   - RCtrl로 녹음 토글 (또는 트레이 메뉴)
   - 활성 창의 커서 위치에 텍스트 직접 입력
   - 트레이 메뉴 → 종료
4. **프로젝트 구조**: `hotkey/`, `input/`, `session/`, `tray/`, `typist/` 추가
5. **로깅**: `%APPDATA%\typed\typed.log`, `-debug` 플래그
6. **의존성**: `energye/systray`, `golang.org/x/sys` 추가

### 영향 범위
- `README.md` 1개 파일

---

## 검증

### P1-1
- `go build ./cmd/typed/` 빌드 성공
- (수동) `Start()` 두 번 호출 시 두 번째가 에러 반환 확인

### P1-2
- `go test ./internal/typist/` — 6개 테스트 통과
- `go build ./cmd/typed/` — 빌드 성공
- (수동) 메모장에서 음성 인식 → interim 교체가 원자적으로 동작 확인

### P1-3
- README 내용이 실제 빌드/실행 방법과 일치하는지 확인

## 작업 순서

1. P1-1 hotkey guard (독립, 가장 작음)
2. P1-2 SendInput 배치 (typist 인터페이스 변경 포함)
3. P1-3 README (구현 완료 후 최종 상태 반영)
