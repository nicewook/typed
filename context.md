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
  typist/typist.go      TranscriptRenderer 구현, 안전 모드 포함
  capsule/              캡슐 이퀄라이저 마크 그리기 (표시창 프레임, 트레이 아이콘, ICO 인코딩)
  overlay/              녹음 중 화면 하단 표시창. per-pixel alpha layered window(UpdateLayeredWindow)에 capsule 프레임을 33ms마다 렌더
cmd/genicons/           트레이 아이콘 재생성: go run ./cmd/genicons (-preview로 확대 미리보기 PNG)
```

## 패키지 의존 방향

```text
main → session, hotkey, tray, typist, input, deepgram, display
session → audio, deepgram
typist → (외부 의존 없음, TypeFunc/BackspaceFunc 주입)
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

### Typist 안전 모드

- `SendInput` 반환값은 전체 입력 수와 같아야 성공
- partial send 또는 backspace/type 실패 시 `desynced` 안전 모드로 전환
- 안전 모드에서는 interim 덮어쓰기를 멈추고 한 번만 사용자에게 알림
- 다음 final은 append-only로 입력하고 내부 상태를 초기화해 다음 발화부터 재동기화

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
| github.com/gen2brain/malgo | v0.11.24 | 마이크 캡처 |
| github.com/deepgram/deepgram-go-sdk/v3 | v3.5.0 | STT WebSocket |
| golang.org/x/sys/windows | v0.42.0 | Windows API |
| golang.org/x/sync | v0.20.0 | errgroup |
