> Historical document. This file describes the earlier console-app architecture and is superseded by [README.md](../../README.md) and [context.md](../../context.md).

# typed — 실시간 한국어 음성인식(STT) 콘솔 애플리케이션

## 1. 프로젝트 개요

Windows 콘솔에서 마이크 입력을 실시간으로 한국어 텍스트로 변환하는 CLI 도구.
말하는 동안 중간 결과가 즉시 표시되고, 문장이 완성되면 확정 텍스트로 출력된다.

### 핵심 사용자 경험

```
$ typed.exe

=== typed — 실시간 음성인식 ===
마이크가 연결되었습니다. 말씀하세요. (Ctrl+C: 종료)

오늘 날씨가 정말 좋_          ← 중간 결과 (같은 줄에 덮어쓰기)
오늘 날씨가 정말 좋습니다.     ← 최종 결과 (줄바꿈으로 확정)
내일은 비가 올 수도 있_        ← 다음 문장 중간 결과
내일은 비가 올 수도 있대요.    ← 최종 결과
```

## 2. 기술 스택

| 구분 | 기술 | 비고 |
|------|------|------|
| 언어 | Go 1.26+ | CGO 필요 (malgo) |
| 플랫폼 | Windows 10/11 x64 | 기본 마이크 사용 |
| STT API | Deepgram Streaming API | WebSocket 기반, `nova-2` 모델 |
| 오디오 캡처 | `github.com/gen2brain/malgo` v0.11.24 | MiniAudio Go 바인딩 |
| Deepgram SDK | `github.com/deepgram/deepgram-go-sdk/v3` v3.5.0 | WebSocket 클라이언트 + 콜백 |
| C 컴파일러 | MinGW-w64 (GCC) | `winget install BrechtSanders.WinLibs.POSIX.UCRT` |

## 3. 시스템 아키텍처

```
┌──────────────┐  PCM bytes  ┌────────────┐  chan []byte  ┌──────────────┐  WebSocket  ┌──────────────┐
│  마이크      │ ──────────→ │  audio/    │ ───────────→ │  전송        │ ──────────→ │  Deepgram    │
│  (malgo)     │  16kHz/16bit│  capture   │  비동기 버퍼  │  고루틴      │  Write()    │  nova-2      │
└──────────────┘    mono     └────────────┘              └──────────────┘             └──────┬───────┘
                                                                                            │
                                              JSON 콜백 (interim/final)                     │
                                                                                            │
┌──────────────┐  텍스트 출력  ┌──────────────────┐  TranscriptRenderer    MessageResponse  │
│  stdout      │ ←─────────── │  display/console  │ ←──────────────────────────────────────┘
│  (콘솔)      │   포맷팅 적용 │  렌더러           │   IsFinal 분기
└──────────────┘              └──────────────────┘
```

### 데이터 흐름

1. `malgo`가 Windows 기본 마이크에서 오디오 스트림(PCM S16, 16kHz, mono)을 캡처
2. malgo 콜백(C 스레드)에서 `chan []byte`에 non-blocking send — **네트워크 I/O와 분리**
3. 별도 전송 고루틴이 채널에서 읽어 Deepgram SDK의 `WSCallback.Write()`로 전달
4. Deepgram `nova-2` 모델이 한국어 음성을 텍스트로 변환하여 WebSocket으로 반환
5. `LiveMessageCallback.Message()` 콜백에서 `IsFinal` 값에 따라 분기 처리:
   - `IsFinal=false` → 같은 줄에 덮어쓰기 (중간 결과)
   - `IsFinal=true` → 줄바꿈 후 확정 출력 (최종 결과)

### 비동기 버퍼 설계

malgo 콜백은 C 스레드에서 호출되므로 네트워크 I/O(WebSocket Write)를 직접 호출하면
블로킹 시 오디오 프레임이 드롭된다. 반드시 중간 버퍼를 통해 분리해야 한다.

```go
// audio/capture.go — malgo 콜백 내부 (C 스레드)
select {
case audioCh <- chunk:
default:
    // channel full — 드롭 카운트 증가, 로깅
    droppedFrames.Add(1)
}

// 별도 전송 고루틴 (Go 스레드)
for chunk := range audioCh {
    w.Write(chunk)  // WebSocket Write — 블로킹 허용
}
```

- **채널 용량:** 64개 슬롯 (period 20ms 기준 약 1.3초 분량)
- **overflow 정책:** non-blocking send (`select + default`), 드롭 시 카운터 증가
- **채널이 정상이면** 거의 비어 있음 — 네트워크 지연 시에만 버퍼 역할

### 오디오 캡처 설정

| 파라미터 | 값 | 이유 |
|----------|-----|------|
| `Format` | `FormatS16` | 16bit PCM, Deepgram 요구 포맷 |
| `SampleRate` | `16000` | Deepgram 권장. 대역폭 32KB/s |
| `Channels` | `1` | mono, 음성 인식에 충분 |
| `PeriodSizeInMilliseconds` | `20` | 콜백 주기 20ms (320 frames). 레이턴시와 오버헤드 균형 |
| `Periods` | `3` | 내부 버퍼 60ms (3 periods). 안정적 캡처 |

**샘플레이트 검증:** 대부분의 USB 마이크/헤드셋은 44.1/48kHz만 지원하며, MiniAudio가
내부적으로 리샘플링한다. 캡처 시작 후 `device.SampleRate()`로 실제 적용된 값을 확인하고,
요청값(16kHz)과 다르면 경고 로그를 출력한다.

## 4. 패키지 구조 및 역할

```
typed/
├── cmd/typed/
│   └── main.go                  오케스트레이션: 시그널 처리, 컴포넌트 연결, 생명주기 관리
├── internal/
│   ├── audio/
│   │   └── capture.go           malgo 마이크 캡처. StreamTo(ctx, chan) 스트리밍
│   ├── deepgram/
│   │   ├── client.go            Deepgram WSCallback 래퍼. io.Writer 구현
│   │   └── handler.go           LiveMessageCallback 구현. TranscriptRenderer 인터페이스 호출
│   └── display/
│       └── console.go           ConsoleRenderer. TranscriptRenderer 구현체
└── docs/
    └── SPEC.md
```

### 패키지 의존 방향

```
main → audio, deepgram, display
deepgram/handler → TranscriptRenderer 인터페이스 (display를 직접 참조하지 않음)
audio → 외부 의존 없음 (chan []byte로 출력)
display → 외부 의존 없음 (io.Writer로 출력)
```

### TranscriptRenderer 인터페이스

`deepgram/handler`가 `display` 패키지를 직접 참조하면 결합도가 높아지고
테스트 시 모킹이 불가능하다. 소비자 측(deepgram 패키지)에 인터페이스를 정의한다.

```go
// internal/deepgram/handler.go
type TranscriptRenderer interface {
    RenderInterim(text string)
    RenderFinal(text string)
}

type Handler struct {
    BaseHandler                    // no-op 임베딩 (아래 참조)
    renderer TranscriptRenderer
}
```

`display.ConsoleRenderer`가 이 인터페이스를 구현하며, `main`에서 주입한다.

## 5. Deepgram API 연동 규격

### WebSocket 연결

- **SDK 함수:** `client.NewUsingCallbackWithDefaults(ctx, tOptions, callback)`
- **ClientOptions:** `EnableKeepAlive: true` (SDK가 5초 주기로 자동 KeepAlive 전송)
- **인증:** 환경변수 `DEEPGRAM_API_KEY` 자동 사용
- **Endpoint:** `wss://api.deepgram.com/v1/listen` (SDK 내부 처리)
- **연결 재시도:** SDK 기본값 `DefaultConnectRetry = 3`회

### LiveTranscriptionOptions

```go
tOptions := &interfaces.LiveTranscriptionOptions{
    Model:          "nova-2",
    Language:       "ko",
    Encoding:       "linear16",
    SampleRate:     16000,
    Channels:       1,
    SmartFormat:    true,       // Punctuate 포함 — 별도 설정 불필요
    InterimResults: true,
    UtteranceEndMs: "1000",
    VadEvents:      true,
}
```

| 파라미터 | 값 | 이유 |
|----------|-----|------|
| `Model` | `nova-2` | 검증된 다국어 모델. nova-3 비교 테스트는 Phase 3에서 수행 |
| `Language` | `ko` | 한국어 고정 (언어 감지 지연 방지) |
| `InterimResults` | `true` | 실시간 중간 결과 수신 |
| `UtteranceEndMs` | `"1000"` | 1초 묵음 후 발화 종료 감지. 환경변수 `TYPED_UTTERANCE_END_MS`로 오버라이드 가능 |
| `VadEvents` | `true` | 음성 활동 감지 이벤트 수신 |
| `SmartFormat` | `true` | 숫자/날짜 자동 포맷팅 (Punctuate 포함) |

### LiveMessageCallback 구현

8개 메서드 전부 구현이 필수이나, 실제 로직이 필요한 것은 `Message`, `Error`, `Close` 3개뿐이다.
나머지 5개는 `BaseHandler` 임베딩으로 no-op 기본 구현을 제공한다.

```go
// no-op 기본 구현
type BaseHandler struct{}
func (BaseHandler) Open(*api.OpenResponse) error              { return nil }
func (BaseHandler) Metadata(*api.MetadataResponse) error      { return nil }
func (BaseHandler) SpeechStarted(*api.SpeechStartedResponse) error { return nil }
func (BaseHandler) UtteranceEnd(*api.UtteranceEndResponse) error   { return nil }
func (BaseHandler) UnhandledEvent([]byte) error               { return nil }

// 실제 핸들러 — Message, Error, Close만 오버라이드
type Handler struct {
    BaseHandler
    renderer TranscriptRenderer
}
```

**Message 콜백 분기 로직:**

```
mr.Channel.Alternatives[0].Transcript 추출
  ├── 빈 문자열 → 무시
  ├── mr.IsFinal == false → renderer.RenderInterim(text)
  └── mr.IsFinal == true  → renderer.RenderFinal(text)
```

### 오디오 전송 방식

Deepgram `WSCallback`은 `io.Writer`를 구현한다. 단, malgo 콜백에서 직접 호출하지 않고
비동기 채널을 통해 전달한다 (섹션 3 참조).

```go
// audio/capture.go
func (c *Capture) StreamTo(ctx context.Context, audioCh chan<- []byte) error
    // malgo 콜백 → non-blocking send to audioCh
```

### 연결 제어

- `dgClient.Connect()` — WebSocket 연결 수립 (내부 3회 재시도)
- KeepAlive — `EnableKeepAlive: true` 설정 시 SDK가 5초 주기 자동 전송
- `dgClient.Finalize()` — 버퍼 flush 및 최종 결과 요청
- `dgClient.Finish()` — 리소스 정리

## 6. 콘솔 출력 규격

### 중간 결과 (Interim)

- `\r` (캐리지 리턴)으로 현재 줄 시작 위치로 이동
- 텍스트 출력 후 나머지 영역을 공백으로 클리어
- 줄바꿈 없음 → 다음 중간 결과가 같은 줄을 덮어씀

### 최종 결과 (Final)

- `\r`로 중간 결과를 지우고 확정 텍스트 출력
- `\n` 줄바꿈으로 확정

### 동시성

- `ConsoleRenderer`는 `sync.Mutex`로 보호
- Mutex 보호 범위: `\r` + 텍스트 출력 + 공백 클리어까지 원자적으로 감싸야 함
- 콜백 고루틴에서 호출되므로 race condition 방지 필수

### 테스트 가능성

- `ConsoleRenderer`는 생성자에서 `io.Writer`를 주입받아 `os.Stdout` 직접 참조를 피한다
- 테스트 시 `bytes.Buffer`를 주입하여 출력 검증 가능

## 7. 핵심 기능 요구사항 (MVP)

1. **마이크 자동 연결:** 앱 실행 시 Windows 기본 마이크를 자동 인식하고 캡처 시작
2. **실시간 스트리밍:** 마이크 입력을 비동기 버퍼를 통해 Deepgram WebSocket에 전송
3. **중간/최종 결과 구분 출력:**
   - `IsFinal=false` → 같은 줄 덮어쓰기 (타이핑되는 느낌)
   - `IsFinal=true` → 줄바꿈으로 확정
4. **Graceful Shutdown:** 아래 섹션 8의 종료 시퀀스를 따름

## 8. 실행 흐름 (main.go)

`main()`은 `run() error` 패턴을 사용한다. `os.Exit`를 main 최외곽에서만 호출하여
defer가 항상 실행되도록 보장한다.

```go
func main() {
    if err := run(); err != nil {
        fmt.Fprintf(os.Stderr, "error: %v\n", err)
        os.Exit(1)
    }
}
```

### run() 실행 흐름

```
 1. DEEPGRAM_API_KEY 환경변수 확인 (없으면 에러 반환)
 2. sigCtx := signal.NotifyContext(SIGINT, SIGTERM)
 3. renderer := display.NewConsoleRenderer(os.Stdout)
 4. handler := deepgram.NewHandler(renderer)
 5. dgClient := deepgram.NewClient(handler)  → EnableKeepAlive: true
 6. dgClient.Connect()
 7. audioCh := make(chan []byte, 64)
 8. mic := audio.NewCapture()
 9. errgroup으로 고루틴 관리:
    - 고루틴 1: mic.StreamTo(sigCtx, audioCh) — 마이크 → 채널
    - 고루틴 2: 채널 소비 → dgClient.Write() — 채널 → WebSocket
10. errgroup.Wait() 또는 시그널 수신 시 → shutdown 시퀀스 진입
```

### Context 분리

```
sigCtx (앱 수명)
  ├── 마이크 캡처 고루틴에 전달
  └── 채널 소비 고루틴에 전달

shutdownCtx (종료 전용, sigCtx와 독립)
  └── Finalize() 호출 시 사용 — sigCtx가 취소된 후에도 유효해야 함
```

`signal.NotifyContext`의 sigCtx가 취소되면 SDK WebSocket도 종료될 수 있으므로,
Finalize 호출에는 `context.WithTimeout(context.Background(), 2*time.Second)`를 사용한다.

### Graceful Shutdown 시퀀스

```
Ctrl+C (SIGINT)
  │
  ├─ 1. sigCtx 취소 → malgo 캡처 중지
  │
  ├─ 2. audioCh close → 소비 고루틴이 잔여 데이터를 모두 Write
  │
  ├─ 3. shutdownCtx로 Finalize() 호출 — 남은 버퍼 flush, 최종 결과 요청
  │
  ├─ 4. 최종 IsFinal 응답 대기 (타임아웃 2초)
  │
  ├─ 5. WaitGroup.Wait() — 전체 hard deadline 3초
  │
  └─ 6. Finish() + 리소스 정리 (defer 역순)
```

**핵심:** 2단계에서 채널 잔여 데이터를 flush해야 마지막 발화가 잘리지 않는다.

## 9. 예외 처리

| 상황 | 처리 |
|------|------|
| `DEEPGRAM_API_KEY` 미설정 | 에러 메시지 → `run()` error 반환 |
| API 키 만료/무효 (401/403) | Error 콜백에서 에러 로깅 → 재연결 건너뛰기 → 종료 |
| 마이크 없음 / 권한 부족 | `malgo init` 실패 → error 반환 |
| 마이크 독점 모드 (다른 앱 사용 중) | `malgo device init` 실패 → error 반환 |
| WebSocket 연결 실패 | SDK 내부 3회 재시도 후 실패 → error 반환 |
| 네트워크 단절 (런타임) | Error 콜백에서 로깅 + 사용자 알림. 재연결은 Phase 3 |
| 오디오 채널 overflow | non-blocking send, 드롭 카운터 증가, 로그 경고 |
| 빈 전사 결과 | 무시 (출력하지 않음) |
| 리샘플링 불일치 | 캡처 시작 시 실제 샘플레이트 확인, 불일치 시 경고 로그 |

### 에러 전파 패턴

- `fmt.Errorf("context: %w", err)` 패턴으로 error wrapping — `errors.Is/As`로 검사 가능
- 고루틴 에러는 `errgroup`으로 통합 관리
- `errgroup` 사용 시 일시적 에러(네트워크 지연)와 치명적 에러(인증 실패)를 구분하여,
  치명적 에러만 context 취소로 전파

## 10. 개발 단계

### Phase 1: REST API 검증 (완료)

- [x] Deepgram API 키 발급 및 환경변수 설정
- [x] Go 프로젝트 초기화, 의존성 설치
- [x] malgo 마이크 캡처 → PCM 버퍼 저장 → REST API 전송 → 텍스트 반환
- [x] 빌드 성공 확인 (typed.exe)

### Phase 2: WebSocket 실시간 전환 (현재)

**아키텍처:**
- [ ] `main.go`를 `run() error` 패턴으로 변경
- [ ] `internal/deepgram/handler.go` — `TranscriptRenderer` 인터페이스 + `BaseHandler` 임베딩
- [ ] `internal/audio/capture.go` — `Record()` → `StreamTo(ctx, chan)` 전환 + 비동기 버퍼
- [ ] malgo 디바이스 설정: period 20ms, periods 3
- [ ] 샘플레이트 검증 로직 (실제 적용값 확인 + 경고)

**연동:**
- [ ] `internal/deepgram/client.go` — REST → WSCallback 전환
- [ ] `ClientOptions{EnableKeepAlive: true}` 설정
- [ ] `internal/display/console.go` — ConsoleRenderer (io.Writer 주입)
- [ ] `cmd/typed/main.go` — errgroup 기반 고루틴 관리, context 분리

**검증:**
- [ ] 실제 마이크 테스트 (한국어 음성 → 콘솔 중간/최종 결과 출력)
- [ ] Graceful shutdown 검증 (채널 drain → Finalize → 대기 → 정리)
- [ ] handler 유닛 테스트 (mock TranscriptRenderer 주입)
- [ ] display 유닛 테스트 (bytes.Buffer 주입)

### Phase 3: 안정화

- [ ] Error 콜백에서 `AttemptReconnect(ctx, 3)` — 인증 에러(401/403) 시 건너뛰기
- [ ] 재연결 중 오디오 채널 drain 후 새 오디오만 전송
- [ ] nova-2 vs nova-3 한국어 정확도 비교 테스트
- [ ] 오디오 장치 핫플러그 대응 (마이크 분리/재연결)
- [ ] 클라이언트 사이드 오디오 레벨(RMS) 모니터링

### Phase 4: 배포 최적화

- [ ] `go build -ldflags "-s -w"` 바이너리 크기 최소화
- [ ] 실행 시 버전 정보 출력
- [ ] 에러 메시지 한국어화
- [ ] `log/slog` 기반 구조화 로깅
- [ ] end-to-end latency 모니터링
