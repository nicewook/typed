# typed — 프로젝트 컨텍스트

## 현재 단계

Phase 2 tray 앱 기반이 동작 중이다. 현재 작업의 초점은 종료 계약, GUI 오류 표면, 입력 안전 모드, 문서 정합성을 강화하는 것이다.

## 아키텍처

```text
cmd/typed/main.go       플래그 파싱, 로깅 설정, 컴포넌트 연결, tray.Run() 블로킹
internal/
  audio/capture.go      malgo 마이크 캡처, StreamTo(ctx, chan)
  deepgram/
    client.go           Deepgram WSCallback 래퍼
    handler.go          LiveMessageCallback 구현, TranscriptRenderer 콜백
  display/console.go    ConsoleRenderer (디버그 모드 전용)
  hotkey/
    hook_windows.go     WH_KEYBOARD_LL 글로벌 훅, RCtrl keyup 토글
  input/
    sendinput_windows.go  Windows SendInput API
  session/manager.go    Idle/Recording/Stopping 상태머신, graceful stop, Shutdown(ctx)
  tray/
    tray.go             energye/systray 트레이 아이콘 + 메뉴 + 알림
    sounds.go           녹음 시작/정지 사운드 재생
  dictation/            문장 단위 입력, 음성 명령, 교정 인터페이스 (TranscriptRenderer + Boundary/Session 훅)
  editor/               dictation의 Windows 구현: SendInput 출력, 지우기 보호 Guard
  capsule/              캡슐 이퀄라이저 마크 그리기 (표시창 프레임, 트레이 아이콘, ICO 인코딩)
  overlay/              녹음 중 화면 하단 표시창. per-pixel alpha layered window(UpdateLayeredWindow)에 capsule 프레임을 33ms마다 렌더
cmd/genicons/           트레이 아이콘 재생성: go run ./cmd/genicons (-preview로 확대 미리보기 PNG)
cmd/sttprobe/           WAV를 실시간 속도로 STT에 흘려 이벤트·지연을 출력 (-pipeline이면 dictation이 무엇을 입력할지도 출력)
```

## 패키지 의존 방향

```text
main → session, hotkey, tray, dictation, editor, deepgram, display, overlay
session → audio, deepgram
dictation → (외부 의존 없음, Output/Guard/Corrector 주입)
editor → input, hotkey
hotkey → (Windows API 직접 호출)
tray → (energye/systray, Windows Shell_NotifyIcon)
input → (Windows SendInput API)
```

## 핵심 설계 결정

### 핫키: RCtrl

- VK_RCONTROL(0xA3) 사용
- `WM_KEYUP` 기준으로 토글하여 홀드 auto-repeat를 막음
- 300ms 디바운스는 보조 보호로 유지
- 등록 실패 시 앱은 종료하지 않고 tray-only 모드로 강등

### 시스템 트레이

- `energye/systray` v1.0.3 사용
- `.Click(fn)` 콜백 패턴
- `ShowNotification`은 `Shell_NotifyIconW` 직접 호출
- 내부 tray icon ID = 100, 클래스명 = `SystrayClass`
- 상태는 `Idle`, `Recording`, `Stopping`을 명시적으로 노출
- `Stopping` 동안 메뉴 토글은 비활성화하고 제목을 `정리 중...`으로 변경

### GUI 모드 로깅과 시작 오류

- `-H windowsgui` 빌드 시 os.Stderr가 무효이므로 `%APPDATA%\typed\typed.log`로 리다이렉트
- `-debug` 플래그는 콘솔 모드 + ConsoleRenderer 활성화
- 로그 초기화 실패와 API 키 누락은 MessageBox 후 종료
- hotkey 등록 실패는 fatal이 아니라 degraded mode

### 세션 종료 계약

- 사용자 정지: 캡처 중단 → 오디오 채널 drain → `Finalize()` → bounded wait → 필요 시 강제 종료
- 앱 종료: `Shutdown(ctx)`로 bounded graceful stop을 시도하고 timeout이면 abort
- Deepgram 오류: graceful drain 없이 즉시 abort 후 오류 1회 보고
- `sessionDone`이 닫힌 뒤 `Idle` 콜백을 호출해 재시작 경쟁을 줄임

### 문장 단위 입력 (dictation)

- interim은 입력하지 않는다. final을 모았다가 경계(speech_final, UtteranceEnd, finalize 응답)에서 한 문장으로 확정한다. 240자를 넘으면 경계 없이도 확정한다.
- Deepgram 콜백은 작업을 큐에 넣기만 하고, 하나의 worker goroutine이 명령 판정 → (선택) 교정 → 입력을 순서대로 한다.
- 음성 명령은 문장 전체가 명령어일 때만 실행한다. 예외는 문장 끝의 "오버"로, 앞 문장을 입력한 뒤 Enter를 누른다.
- typed가 입력한 문장은 스택에 쌓는다. 지우기와 앞 문장 교체는 스택의 맨 위가 `Guard.Valid`일 때만 한다.
- `editor.Guard`는 입력 직후의 사용자 입력 계수(`hotkey.ActivityCount`: 주입되지 않은 키다운·클릭, RCtrl과 단독 수식키 제외)와 전경 창을 기록하고, 둘 중 하나라도 바뀌면 무효로 본다.
- 사용자 활동이 끼면 그 전의 스택을 버려서 스택은 항상 연속된 문장만 담는다. `BeginSession`도 스택을 비운다.
- 교정기(`dictation.Corrector`)는 선택이다. 오류, 1.5초 초과, 길이 검증 실패 시 원문을 입력한다. 앞 문장 교체는 앞 문장이 보호 조건을 통과할 때만 하고, 아니면 append로 바뀐다.

### 녹음 준비와 종료 시간 제한

- `Recording` 상태는 연결 전에 들어간다. 시작음과 캡슐은 `SetReadyCallback`(Deepgram 연결 + 마이크 캡처 시작 후)에서 낸다.
- 사용자 중지 후 `stopDeadline`(4초) 안에 오디오 전송이 끝나지 않으면 transport를 abort하고, 멈춘 write는 기다리지 않는다.
- Finalize는 소켓 종료가 아니라 `from_finalize` 응답(`Handler.FlushDone`)을 기다린다. 최대 1.5초.
- 소켓 종료(`Finish`)는 1초까지만 기다린다. SDK의 Stop이 멈춘 write와 같은 lock을 잡기 때문이다.
- 렌더러의 `EndSession`은 마지막에 실행되어 남은 문장을 입력한다. 최대 4초.

### 문서 진실원

- `README.md`는 사용자 기준 현재 문서
- `context.md`는 유지보수자 기준 현재 문서
- `docs/archive/`는 과거 콘솔/초기 계획 문서
- `docs/superpowers/`는 에이전트 계획 산출물

## 빌드

```powershell
# 디버그 빌드
$env:CGO_ENABLED = "1"
go build -o typed.exe ./cmd/typed/

# GUI 빌드
$env:CGO_ENABLED = "1"
go build -ldflags "-H windowsgui" -o typed.exe ./cmd/typed/

# 디버그 실행
.\typed.exe -debug
```

## 주요 의존성

| 패키지 | 버전 | 용도 |
|--------|------|------|
| github.com/energye/systray | v1.0.3 | 시스템 트레이 |
| github.com/gen2brain/malgo | v0.11.26 | 마이크 캡처 |
| github.com/deepgram/deepgram-go-sdk/v3 | v3.8.0 | STT WebSocket (nova-3, ko) |
| golang.org/x/sys/windows | v0.49.0 | Windows API |
| golang.org/x/image | v0.47.0 | 캡슐 표시창·아이콘 안티앨리어싱 |
