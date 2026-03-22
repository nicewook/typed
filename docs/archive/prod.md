> Historical document. This file contains the earlier console/WebSocket implementation plan and is superseded by [README.md](../../README.md) and [context.md](../../context.md).

# typed Phase 2 구현 계획: WebSocket 실시간 스트리밍 (TDD)

## Context

Phase 1(REST 배치)이 완료된 상태에서 SPEC.md에 따라 Phase 2(WebSocket 실시간 스트리밍)로 전환한다.
3인 전문가 리뷰를 거쳐 확정된 아키텍처: malgo C 콜백 → `chan []byte` 비동기 버퍼 → 전송 고루틴 → WebSocket Write.
TDD(Red → Green → Refactor) 사이클로 바텀업 순서로 구현한다.

## 의존 그래프 & 실행 순서

```
Step 1: display (leaf, 의존 없음)
Step 2: deepgram/handler + 인터페이스 호환 검증    ← 1,2 순서 무관
Step 3: audio/capture StreamTo 추가               ← 독립, 1~2와 순서 무관
Step 4: SDK API spike + deepgram/client 전환       ← 2 완료 후
Step 5: cmd/typed/main.go 오케스트레이션           ← 전부 완료 후
Step 6: 전체 통합 검증                             ← 5 완료 후
```

### Git 전략

- 각 Step 완료 시 커밋: `feat(패키지): 변경 설명`
- **Step 4 착수 전 `git tag phase1-complete`** — 롤백 지점 확보
- Step 4에서 기존 REST 코드를 즉시 삭제하지 않고 deprecated로 유지 → Step 5에서 제거

---

## Step 1: `internal/display` — ConsoleRenderer

### 테스트 먼저 (`internal/display/console_test.go` 신규)

| 테스트 | 검증 |
|--------|------|
| `TestRenderInterim_WritesWithCarriageReturn` | `RenderInterim("안녕")` → buffer에 `\r안녕` 포함 |
| `TestRenderInterim_ClearsPreviousLongerText` | 긴 interim 후 짧은 interim → 잔여 문자가 공백으로 덮임 |
| `TestRenderInterim_CJKWidthPadding` | `"안녕하세요"`(폭10) 후 `"Hi"`(폭2) → 8칸 공백 패딩 |
| `TestRenderInterim_MixedASCIIAndCJK` | `"Hello안녕"`(폭9) 후 `"AB"`(폭2) → 올바른 패딩 |
| `TestRenderInterim_EmptyString` | `RenderInterim("")` → 패닉 없이 처리 |
| `TestRenderFinal_WritesWithNewline` | `RenderFinal("완성")` → buffer에 `완성\n` 포함 |
| `TestRenderInterimThenFinal_Sequence` | interim 여러 번 → final 한 번 → 최종 출력 형태 검증 |
| `TestConsoleRenderer_ConcurrentSafety` | 10개 고루틴 동시 호출 → `go test -race` 통과 |

### 구현 (`internal/display/console.go` 신규)

- `ConsoleRenderer` struct: `w io.Writer`, `mu sync.Mutex`, `lastWidth int`
- `NewConsoleRenderer(w io.Writer) *ConsoleRenderer`
- `RenderInterim(text string)`: `\r` + text + 공백패딩(lastWidth - 현재 표시폭)
- `RenderFinal(text string)`: `\r` + text + 공백패딩 + `\n`, lastWidth 초기화
- **CJK 표시 폭:** `go-runewidth` 패키지로 터미널 표시 폭 계산 (한글 2칸, ASCII 1칸)
- Mutex: `\r` + 텍스트 + 공백 클리어까지 원자적으로 보호

### 완료 조건

```bash
go test ./internal/display/ -race -v    # 전체 PASS, race 경고 없음
```

---

## Step 2: `internal/deepgram` — Handler + TranscriptRenderer 인터페이스

### 테스트 먼저 (`internal/deepgram/handler_test.go` 신규)

mock renderer + 테스트 데이터 팩토리:
```go
type mockRenderer struct {
    interimCalls []string
    finalCalls   []string
    mu           sync.Mutex
}

// 테스트 데이터 팩토리 — SDK 구조체 직접 생성 중복 제거
func newMessageResponse(transcript string, isFinal bool) *msginterfaces.MessageResponse {
    return &msginterfaces.MessageResponse{
        IsFinal: isFinal,
        Channel: msginterfaces.Channel{
            Alternatives: []msginterfaces.Alternative{{Transcript: transcript}},
        },
    }
}
```

| 테스트 | 검증 |
|--------|------|
| `TestHandler_Message_Interim` | `IsFinal=false` → `mockRenderer.RenderInterim` 호출됨 |
| `TestHandler_Message_Final` | `IsFinal=true` → `mockRenderer.RenderFinal` 호출됨 |
| `TestHandler_Message_EmptyTranscript` | 빈 transcript → `len(interimCalls)==0 && len(finalCalls)==0` |
| `TestHandler_Message_WhitespaceOnly` | 공백만 있는 transcript → renderer 호출 없음 |
| `TestHandler_Message_NoAlternatives` | Alternatives 빈 슬라이스 → 패닉 없이 nil 반환 |
| `TestHandler_Message_NilChannel` | Channel이 nil 상태 → 패닉 없이 nil 반환 |
| `TestHandler_Error_LogsToWriter` | Error 콜백 → 에러 메시지가 주입된 writer에 기록됨 |
| `TestHandler_Close_LogsToWriter` | Close 콜백 → 종료 메시지가 주입된 writer에 기록됨 |
| `TestBaseHandler_AllMethodsReturnNil` | BaseHandler 5개 메서드 모두 nil 반환 |
| `TestHandler_SatisfiesLiveMessageCallback` | `var _ msginterfaces.LiveMessageCallback = (*Handler)(nil)` 컴파일 검증 |
| `TestConsoleRenderer_ImplementsTranscriptRenderer` | `var _ deepgram.TranscriptRenderer = (*display.ConsoleRenderer)(nil)` (Step 1 완료 후 display 테스트에 추가) |

### 구현 (`internal/deepgram/handler.go` 신규)

- `TranscriptRenderer` interface: `RenderInterim(string)`, `RenderFinal(string)`
- `BaseHandler` struct: Open, Metadata, SpeechStarted, UtteranceEnd, UnhandledEvent → `return nil`
- `Handler` struct: BaseHandler 임베딩 + `renderer TranscriptRenderer` + `errWriter io.Writer` + `done chan struct{}`
- `NewHandler(renderer TranscriptRenderer, errWriter io.Writer) *Handler`
- `Message()`: Alternatives/Channel nil 체크 → TrimSpace → 빈 문자열 무시 → IsFinal 분기
- `Error()`: errWriter에 에러 메시지 기록
- `Close()`: errWriter에 종료 메시지 기록, `close(h.done)` 신호 전송
- `Done() <-chan struct{}` — shutdown 시 최종 응답 대기용

### 완료 조건

```bash
go test ./internal/deepgram/ -race -v   # 전체 PASS
go vet ./internal/deepgram/             # 경고 없음
# Handler가 LiveMessageCallback 인터페이스 컴파일 타임 만족
# ConsoleRenderer가 TranscriptRenderer 인터페이스 컴파일 타임 만족
```

---

## Step 3: `internal/audio` — StreamTo + non-blocking send

### 테스트 먼저 (`internal/audio/capture_test.go` 신규)

malgo는 하드웨어 의존이므로 순수 로직만 테스트. `trySend` 헬퍼 추출.

| 테스트 | 검증 |
|--------|------|
| `TestTrySend_Available` | 채널 여유 있을 때 → true 반환, 데이터 수신 가능 |
| `TestTrySend_Full` | 채널 가득 찼을 때 → false 반환, 블로킹 없음 |
| `TestTrySend_Full_IncrementsCounter` | 채널 가득 찼을 때 → atomic 카운터 +1 증가 |
| `TestTrySend_Empty` | 빈 데이터 → 전송하지 않음 (false) |
| `TestTrySend_DataIsCopied` | 원본 슬라이스 변경 → 채널에 전달된 데이터 불변 검증 |
| `TestDroppedFrames_Concurrent` | 여러 고루틴에서 동시 드롭 → 정확한 카운트 (`-race` 통과) |

### 구현 (`internal/audio/capture.go` 수정)

기존 `Record()` 유지 + 추가:
- `droppedFrames atomic.Int64` 필드
- `DroppedFrames() int64` 메서드
- `trySend(ch chan<- []byte, data []byte, counter *atomic.Int64) bool` 패키지 내부 헬퍼
  - 빈 데이터 체크 → copy → non-blocking send → 실패 시 counter.Add(1)
- `StreamTo(ctx context.Context, audioCh chan<- []byte) error`:
  - `deviceConfig.PeriodSizeInMilliseconds = 20`, `deviceConfig.Periods = 3`
  - malgo 콜백: `trySend(audioCh, pSample, &c.droppedFrames)`
  - **`<-ctx.Done()` 후 반드시 `device.Stop()` → `device.Uninit()` 순서로 호출**
    - device.Stop()이 반환된 후에는 콜백이 호출되지 않음 (MiniAudio 보장)
    - 이후 리턴 → 호출자가 `close(audioCh)` 안전하게 실행 가능
  - 디바이스 시작 후 `device.SampleRate()` 확인 → 16000 아니면 경고

### close(audioCh) 안전 순서 (핵심)

```go
// errgroup wrapper (main.go에서)
g.Go(func() error {
    defer close(audioCh)         // StreamTo 리턴 후 실행 → device.Stop() 이후이므로 안전
    return mic.StreamTo(egCtx, audioCh)
})

// StreamTo 내부
func (c *Capture) StreamTo(ctx context.Context, audioCh chan<- []byte) error {
    // ... device 초기화 ...
    if err := device.Start(); err != nil { return err }

    <-ctx.Done()

    device.Stop()   // ← 콜백 완전 중지 보장. 이후 audioCh에 send 없음
    device.Uninit()
    return ctx.Err()
}
```

### 완료 조건

```bash
go test ./internal/audio/ -race -v   # trySend + droppedFrames 테스트 PASS
go vet ./internal/audio/             # 경고 없음
```

---

## Step 4: `internal/deepgram` — SDK API spike + WebSocket 클라이언트 래퍼

### 4-0. 사전 검증 (SDK API Spike)

**Step 4 착수 전 반드시 수행.** 전체 계획의 최대 리스크 항목.

```bash
go doc github.com/deepgram/deepgram-go-sdk/v3/pkg/client/listen/v1/websocket
go doc github.com/deepgram/deepgram-go-sdk/v3/pkg/api/listen/v1/websocket/interfaces
```

확인 항목:
- [ ] `NewUsingCallbackWithDefaults` 함수 존재 및 시그니처 확인
- [ ] `LiveMessageCallback` 인터페이스 메서드 목록 8개 일치 확인
- [ ] `MessageResponse.IsFinal`, `Channel.Alternatives[0].Transcript` 필드 구조 확인
- [ ] `WSCallback.Write()`, `Finalize()`, `Connect()` 메서드 시그니처 확인

**API가 다를 경우:** adapter 패턴으로 래핑하여 내부 코드 변경 최소화.

### 4-1. 테스트 먼저 (`internal/deepgram/client_test.go` 신규)

환경변수 테스트는 `t.Setenv()` 사용. **`t.Parallel()` 불가** — 환경변수 공유 상태.

| 테스트 | 검증 |
|--------|------|
| `TestBuildClientOptions_KeepAlive` | `EnableKeepAlive == true` |
| `TestBuildTranscriptionOptions_Defaults` | Model=nova-2, Language=ko, Encoding=linear16, SampleRate=16000, Channels=1, InterimResults=true, SmartFormat=true, VadEvents=true, Punctuate 미설정 |
| `TestBuildTranscriptionOptions_UtteranceEnd_Default` | UtteranceEndMs == "1000" |
| `TestBuildTranscriptionOptions_UtteranceEnd_EnvOverride` | `t.Setenv("TYPED_UTTERANCE_END_MS", "1500")` → "1500" 반환 |
| `TestBuildTranscriptionOptions_UtteranceEnd_InvalidEnv` | `t.Setenv("TYPED_UTTERANCE_END_MS", "abc")` → 기본값 "1000" 폴백 |
| `TestBuildTranscriptionOptions_VadEvents` | `VadEvents == true` |

### 4-2. 구현 (`internal/deepgram/client.go` 전면 재작성)

기존 REST `Transcribe` 함수는 **deprecated 주석과 함께 유지** (Step 5에서 main.go 전환 후 제거).

새 구조 추가:
- `BuildClientOptions() *interfaces.ClientOptions` — `EnableKeepAlive: true`
- `BuildTranscriptionOptions() *interfaces.LiveTranscriptionOptions`
  - `os.Getenv("TYPED_UTTERANCE_END_MS")` 오버라이드 (비숫자 → 기본값 폴백)
  - `VadEvents: true` 포함
- `NewClient(ctx context.Context, handler msginterfaces.LiveMessageCallback) (*Client, error)`
- `Client` struct: `ws *websocketv1.WSCallback`
- 메서드: `Connect() bool`, `Write([]byte) (int, error)`, `Finalize() error`, `Finish()`

**SDK import 경로:**
```go
websocketv1 "github.com/deepgram/deepgram-go-sdk/v3/pkg/client/listen/v1/websocket"
msginterfaces "github.com/deepgram/deepgram-go-sdk/v3/pkg/api/listen/v1/websocket/interfaces"
clientinterfaces "github.com/deepgram/deepgram-go-sdk/v3/pkg/client/interfaces"
```

### 완료 조건

```bash
go test ./internal/deepgram/ -race -v   # handler + client 테스트 전체 PASS
go vet ./internal/deepgram/              # 경고 없음
go mod tidy && go build ./internal/deepgram/   # 의존성 정리 + 컴파일 성공
go build ./cmd/typed/                    # 기존 main.go도 컴파일 성공 (REST 코드 유지)
```

---

## Step 5: `cmd/typed/main.go` — 오케스트레이션

### 테스트 먼저 (`cmd/typed/main_test.go` 신규)

`drainToWriter` 함수를 추출하여 테스트. 환경변수 테스트는 `t.Setenv()` 사용.

| 테스트 | 검증 |
|--------|------|
| `TestRun_MissingAPIKey` | `t.Setenv("DEEPGRAM_API_KEY", "")` → error 반환 |
| `TestDrainToWriter_WritesAllChunks` | 채널에 3개 청크 → close → mock writer에 3번 Write 호출 |
| `TestDrainToWriter_ChannelClose` | close(ch) → 정상 리턴 (nil error) |
| `TestDrainToWriter_WriteError` | writer.Write 에러 → `errors.Is`로 unwrap 가능한 에러 전파 |
| `TestDrainToWriter_ContextCancel` | context 취소 → 즉시 리턴 |
| `TestFinalizeWithTimeout_Completes` | Finalize가 즉시 완료 → 정상 리턴 |
| `TestFinalizeWithTimeout_TimesOut` | Finalize가 블로킹 → 타임아웃 후 리턴 |

### 구현 (`cmd/typed/main.go` 전면 재작성)

**이 Step에서 기존 REST `Transcribe` 함수를 client.go에서 삭제한다.**

```go
func main() {
    if err := run(); err != nil {
        fmt.Fprintf(os.Stderr, "error: %v\n", err)
        os.Exit(1)
    }
}

func run() error {
    // 1. API 키 검증
    // 2. sigCtx, stop := signal.NotifyContext(context.Background(), SIGINT, SIGTERM)
    //    defer stop()
    // 3. renderer := display.NewConsoleRenderer(os.Stdout)
    // 4. handler := deepgram.NewHandler(renderer, os.Stderr)
    // 5. dgClient, err := deepgram.NewClient(context.Background(), handler)
    //    defer dgClient.Finish()  ← defer로 panic 시에도 정리 보장
    // 6. if !dgClient.Connect() { return error }
    // 7. audioCh := make(chan []byte, 64)
    // 8. mic, err := audio.NewCapture()
    //    defer mic.Close()
    // 9. g, egCtx := errgroup.WithContext(sigCtx)  ← WithContext 명시
    //    g.Go: defer close(audioCh); mic.StreamTo(egCtx, audioCh)
    //    g.Go: drainToWriter(egCtx, audioCh, dgClient)
    // 10. g.Wait()
    // 11. 드롭 프레임 로깅: mic.DroppedFrames() > 0 이면 stderr 경고
    // 12. finalizeWithTimeout(dgClient, handler, 2*time.Second)
    // 13. hard deadline safety net (아래 참조)
}
```

### drainToWriter (context 지원)

```go
func drainToWriter(ctx context.Context, audioCh <-chan []byte, w io.Writer) error {
    for {
        select {
        case chunk, ok := <-audioCh:
            if !ok {
                return nil  // 채널 닫힘 → 정상 종료
            }
            if _, err := w.Write(chunk); err != nil {
                return fmt.Errorf("websocket write: %w", err)
            }
        case <-ctx.Done():
            return ctx.Err()
        }
    }
}
```

### Finalize 타임아웃 래퍼

SDK의 `Finalize()`가 context를 받지 않으므로 별도 래퍼 구현:

```go
func finalizeWithTimeout(client *deepgram.Client, handler *deepgram.Handler, timeout time.Duration) {
    done := make(chan struct{})
    go func() {
        client.Finalize()
        // handler.Done()이 닫힐 때까지 대기 — 최종 IsFinal 응답 수신 확인
        <-handler.Done()
        close(done)
    }()
    select {
    case <-done:
        // 정상 완료
    case <-time.After(timeout):
        fmt.Fprintln(os.Stderr, "[warning] finalize timeout, proceeding with shutdown")
    }
}
```

### Hard Deadline 강제 종료

```go
// run() 내 shutdown 진입 시점에 설정
go func() {
    time.Sleep(3 * time.Second)
    fmt.Fprintln(os.Stderr, "[error] shutdown timeout exceeded, forcing exit")
    os.Exit(1)
}()
```

### errgroup + context 전파

```go
g, egCtx := errgroup.WithContext(sigCtx)
// Write 에러 → egCtx 취소 → StreamTo의 ctx.Done() 트리거 → device.Stop() → close(audioCh)
```

### Graceful Shutdown 전체 시퀀스

```
Ctrl+C (SIGINT)
  │
  ├─ 1. sigCtx 취소 → egCtx 취소 → StreamTo: device.Stop() → close(audioCh)
  │
  ├─ 2. drainToWriter: range audioCh 잔여 데이터 모두 Write → 채널 닫힘 후 리턴
  │
  ├─ 3. g.Wait() 완료 — 두 고루틴 모두 종료
  │
  ├─ 4. mic.DroppedFrames() 로깅
  │
  ├─ 5. finalizeWithTimeout(2초) — Finalize + 최종 IsFinal 대기
  │
  ├─ 6. defer dgClient.Finish() + defer mic.Close() 실행
  │
  └─ hard deadline 3초 — safety net
```

**go.mod:** `golang.org/x/sync` (errgroup), `github.com/mattn/go-runewidth` (CJK 폭) 추가

### 완료 조건

```bash
go test ./cmd/typed/ -race -v        # drainToWriter + finalizeWithTimeout + run 테스트 PASS
go test ./... -race -v               # 전체 테스트 PASS
go build -o typed.exe ./cmd/typed/   # 빌드 성공
go vet ./...                         # 전체 경고 없음
```

---

## Step 6: 전체 통합 검증

### 자동 검증

```bash
go test ./... -race -v          # 전체 테스트 PASS
go vet ./...                    # 경고 없음
go build -o typed.exe ./cmd/typed/  # 빌드 성공
go mod tidy                     # 미사용 의존성 정리
```

### 수동 검증 (마이크 필요)

**정상 경로:**
1. `$env:DEEPGRAM_API_KEY = "실제키"` 설정
2. `.\typed.exe` 실행
3. 한국어 발화 → 중간 결과가 같은 줄에서 덮어쓰기 업데이트 확인
4. 문장 완성 → 줄바꿈으로 확정 출력 확인
5. 장시간 묵음(10초+) 후 다시 발화 → 연결 유지 확인 (KeepAlive)
6. Ctrl+C → 마지막 발화 잘림 없이 3초 이내 정상 종료 확인

**에러 경로:**
7. API 키 미설정 → `error: DEEPGRAM_API_KEY...` 메시지 확인 후 즉시 종료
8. 마이크 없음 (비활성화) → `malgo device init:` 에러 메시지 확인 후 즉시 종료
9. 네트워크 끊김 (Wi-Fi off) → 패닉 없이 에러 로그 출력 확인

### 최종 완료 조건

- [ ] `go test ./... -race` 전체 PASS
- [ ] `go vet ./...` 경고 없음
- [ ] `go build` 성공
- [ ] 실시간 한국어 STT 동작 확인 (interim + final)
- [ ] CJK 문자 출력 시 잔여 문자 없이 깨끗한 덮어쓰기
- [ ] Graceful shutdown (채널 drain → Finalize → 3초 이내 종료)
- [ ] KeepAlive 동작 확인 (묵음 후 재발화)
- [ ] 에러 경로 3가지 모두 패닉 없이 정상 종료

---

## 파일 변경 요약

| 파일 | 액션 | Step |
|------|------|------|
| `internal/display/console.go` | 신규 생성 | 1 |
| `internal/display/console_test.go` | 신규 생성 | 1, 2 |
| `internal/deepgram/handler.go` | 신규 생성 | 2 |
| `internal/deepgram/handler_test.go` | 신규 생성 | 2 |
| `internal/audio/capture.go` | 수정 (StreamTo 추가) | 3 |
| `internal/audio/capture_test.go` | 신규 생성 | 3 |
| `internal/deepgram/client.go` | 전면 재작성 (REST deprecated 유지) | 4 |
| `internal/deepgram/client_test.go` | 신규 생성 | 4 |
| `internal/deepgram/client.go` | REST 코드 최종 삭제 | 5 |
| `cmd/typed/main.go` | 전면 재작성 | 5 |
| `cmd/typed/main_test.go` | 신규 생성 | 5 |
| `go.mod` | errgroup + go-runewidth 의존성 추가 | 1, 5 |
