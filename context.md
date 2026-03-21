# typed — 프로젝트 컨텍스트

## 현재 단계: Phase 2 완료 (시스템 트레이 앱)

콘솔 앱 → 시스템 트레이 앱 고도화 완료. 실행 시 콘솔창 없이 트레이 아이콘으로만 동작한다.

## 아키텍처

```
cmd/typed/main.go       플래그 파싱, 로깅 설정, 컴포넌트 연결, tray.Run() 블로킹
internal/
  audio/capture.go      malgo 마이크 캡처, StreamTo(ctx, chan)
  deepgram/
    client.go           Deepgram WSCallback 래퍼, sync.Once로 Init 보호
    handler.go          LiveMessageCallback 구현, TranscriptRenderer 콜백
  display/console.go    ConsoleRenderer (디버그 모드 전용)
  hotkey/
    hook_windows.go     WH_KEYBOARD_LL 글로벌 훅, RCtrl → toggleCh 전송
  input/
    sendinput_windows.go  Windows SendInput API, TypeText/SendBackspaces
  session/manager.go    Idle/Recording/Stopping 상태머신, Toggle/Shutdown
  tray/
    tray.go             energye/systray 트레이 아이콘 + 메뉴 + 알림
    sounds.go           녹음 시작/정지 사운드 재생
  typist/typist.go      TranscriptRenderer 구현, 커서 위치에 타이핑
```

## 패키지 의존 방향

```
main → session, hotkey, tray, typist, input, deepgram, display
session → audio, deepgram
typist → (외부 의존 없음, TypeFunc/BackspaceFunc 주입)
hotkey → (Windows API 직접 호출)
tray → (energye/systray, Windows Shell_NotifyIcon)
input → (Windows SendInput API)
```

## 핵심 설계 결정

### 핫키: RCtrl (오른쪽 Ctrl)
- VK_RCONTROL(0xA3) 사용, 한/영 전환 키와 충돌 없음 확인
- 300ms 디바운스 적용

### 시스템 트레이: energye/systray v1.0.3
- `.Click(fn)` 콜백 패턴 (ClickedCh 채널 아님)
- ShowNotification 미지원 → Shell_NotifyIconW 직접 호출
- 내부 트레이 아이콘 ID = 100 (balloon notification 시 하드코딩 필요)
- 윈도우 클래스명: "SystrayClass" (FindWindowW용)

### Deepgram client.Init() — sync.Once
- 세션마다 NewClient 생성하므로 Init 중복 호출 가능
- flag 패키지 중복 등록 panic 방지를 위해 sync.Once 필수

### GUI 모드 로깅
- `-H windowsgui` 빌드 시 os.Stderr 무효 → 로그파일로 리다이렉트
- 로그 경로: `%APPDATA%\typed\typed.log`
- `-debug` 플래그로 콘솔 모드 + ConsoleRenderer 활성화

### API 키 누락 — windows.MessageBox 안내 다이얼로그
- `validateAPIKey()`가 `DEEPGRAM_API_KEY` 환경변수 존재 여부를 검사
- 누락 시 `windows.MessageBox`(MB_OK | MB_ICONERROR)로 한국어 설치 안내 표시 후 `os.Exit(1)`
- 문자열 변환: `windows.UTF16PtrFromString` 사용 (별도 유틸 없음 — YAGNI)
- 다이얼로그는 logging 설정 이후, 컴포넌트 초기화 이전 순서로 호출
- GUI 빌드에서도 MessageBox는 정상 동작 (tray 초기화 전 유일한 사용자 알림 수단)

### SendInput — INPUT 구조체 ABI
- amd64: type(4) + _pad(4) + data([4]uintptr=32) = 40바이트
- Go가 C union 패딩을 자동 삽입하지 않으므로 명시적 `_pad uint32` 필수
- KEYEVENTF_UNICODE로 한글 완성형 직접 주입 (IME 우회)

## 빌드

```powershell
# 디버그 빌드 (콘솔)
go build -o typed.exe ./cmd/typed/

# 배포 빌드 (GUI, 콘솔 없음)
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
