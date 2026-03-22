# typed

Windows 시스템 트레이에서 동작하는 한국어 음성 입력 앱이다. 마이크로 말하면 Deepgram STT 결과가 현재 커서 위치에 직접 입력된다.

## 현재 동작

- 기본 실행 형태는 트레이 앱이다.
- 오른쪽 Ctrl을 뗄 때 녹음이 시작/중지된다.
- 녹음 중에는 interim 결과를 현재 커서 위치에 덮어쓰고, 최종 결과가 오면 확정 텍스트를 입력한다.
- 정지 시에는 마이크 캡처를 먼저 멈추고, 남은 오디오를 비운 뒤 bounded graceful stop을 수행한다.
- 입력 상태가 어긋나면 안전 모드로 들어가 interim 덮어쓰기를 멈추고, 다음 final부터 다시 동기화를 시작한다.
- 글로벌 hotkey 등록에 실패하면 앱은 종료하지 않고 tray-only 모드로 계속 실행된다.

## 사전 요구사항

- Windows 10/11 x64
- [Go 1.26+](https://go.dev/dl/)
- GCC (MinGW-w64)
- [Deepgram API 키](https://console.deepgram.com/)

`malgo`가 CGO를 사용하므로 빌드 시 `CGO_ENABLED=1`과 GCC가 필요하다.

### GCC 설치

```powershell
winget install BrechtSanders.WinLibs.POSIX.UCRT
```

## API 키 설정

### 1. Deepgram API 키 발급

1. https://console.deepgram.com/ 에서 회원가입
2. **API Keys** 메뉴에서 새 키 생성
3. 발급된 키를 복사

### 2. 환경변수 설정

PowerShell 현재 세션:

```powershell
$env:DEEPGRAM_API_KEY = "your-api-key-here"
```

PowerShell 영구 설정:

```powershell
[Environment]::SetEnvironmentVariable("DEEPGRAM_API_KEY", "your-api-key-here", "User")
```

CMD:

```cmd
set DEEPGRAM_API_KEY=your-api-key-here
```

## 빌드

디버그 빌드:

```powershell
$env:CGO_ENABLED = "1"
go build -o typed.exe ./cmd/typed/
```

GUI 빌드:

```powershell
$env:CGO_ENABLED = "1"
go build -ldflags "-H windowsgui" -o typed.exe ./cmd/typed/
```

## 실행

GUI 실행:

```powershell
.\typed.exe
```

디버그 실행:

```powershell
.\typed.exe -debug
```

### 실행 시 사용자 경험

- API 키가 없거나 로그 초기화가 실패하면 MessageBox를 띄우고 종료한다.
- tray가 준비되면 실행 알림이 표시된다.
- hotkey가 실패하면 tray 알림으로 알려주고 메뉴만으로 사용할 수 있다.
- `Stopping` 동안 tray 상태는 `정리 중...`으로 바뀌고 추가 토글은 무시된다.

## 프로젝트 구조

```text
typed/
├── cmd/typed/main.go
├── internal/
│   ├── audio/        malgo 캡처
│   ├── deepgram/     WebSocket client + handler
│   ├── display/      debug 콘솔 렌더러
│   ├── hotkey/       글로벌 RCtrl hook
│   ├── input/        Windows SendInput
│   ├── session/      녹음 상태머신과 종료 계약
│   ├── tray/         systray + 알림 + 상태 아이콘
│   └── typist/       커서 위치 타이핑 + 안전 모드
├── context.md        유지보수자용 현재 컨텍스트
└── docs/archive/     과거 콘솔 단계 문서
```

## 문서 기준

- `README.md`: 사용자 기준 현재 동작
- `context.md`: 유지보수자 기준 현재 구현 컨텍스트
- `docs/archive/`: 과거 단계 문서 보관
- `docs/superpowers/`: 에이전트 계획/스펙 산출물
