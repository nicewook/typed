# typed

Windows 시스템 트레이에서 동작하는 한국어 음성 입력 앱이다. 마이크로 말하면 Deepgram STT 결과가 현재 커서 위치에 직접 입력된다.

## 현재 동작

- 기본 실행 형태는 트레이 앱이다.
- 오른쪽 Ctrl을 뗄 때 녹음이 시작/중지된다.
- 마이크가 실제로 준비되면 시작음이 나고 화면 하단에 캡슐 표시창이 뜬다. 시작음 이후에 말하면 첫마디가 잘리지 않는다.
- 말하는 동안에는 입력창에 아무것도 치지 않는다. 말을 잠깐 멈추면(기본 0.6초) 그 사이의 문장을 한 번에 입력한다. 이미 친 글자를 고쳐 쓰지 않으므로 다른 창이나 다른 위치의 글자를 지우지 않는다.
- 정지 시에는 마이크 캡처를 먼저 멈추고, 남은 오디오와 마지막 문장을 처리한 뒤 끝낸다. 네트워크가 멈춰도 몇 초 안에 끝난다.
- 연결이나 마이크 오류로 녹음이 끝나도 캡슐 표시창은 사라진다.
- 글로벌 hotkey 등록에 실패하면 앱은 종료하지 않고 tray-only 모드로 계속 실행된다.

### 음성 명령

명령어는 그 말만 따로 말했을 때만 명령으로 처리한다. "파일을 삭제했어"처럼 문장 속에 들어간 말은 그대로 입력된다.

| 말 | 동작 |
|---|---|
| 오버, 전송, 보내 | Enter. "보고서 보내 오버"처럼 문장 끝에 붙이면 앞의 문장을 입력한 뒤 Enter |
| 지워줘, 삭제, 제거, 취소 | typed가 마지막으로 입력한 문장 하나를 지운다 |
| 다 지워, 전부 지워, 전체 삭제 | 이번 녹음에서 typed가 입력한 문장을 모두 지운다 |
| 그만, 녹음 종료 | 녹음을 끝낸다 |

지우기는 typed가 직접 입력한 글자에만 동작한다. 입력한 뒤에 사용자가 키를 누르거나, 클릭하거나, 다른 창으로 옮기면 그 전의 글자는 지우지 않는다. 이전 녹음에서 입력한 글자도 지우지 않는다.

### 조정 가능한 환경변수

| 이름 | 기본값 | 의미 |
|---|---|---|
| `TYPED_ENDPOINTING_MS` | 600 | 이만큼 말을 멈추면 문장을 입력한다 (100~3000) |
| `TYPED_UTTERANCE_END_MS` | 1000 | 보조 문장 경계. Deepgram 최솟값이 1000이다 (1000~5000) |
| `TYPED_DEBUG_DEEPGRAM` | 없음 | 값이 있으면 Deepgram 원본 이벤트를 로그에 남긴다 |
| `GEMINI_API_KEY` | 없음 | Google AI Studio 키. 있으면 문장마다 Gemini로 교정한 뒤 입력한다 |
| `TYPED_GEMINI_MODEL` | gemini-3.5-flash-lite | 교정 모델 |
| `TYPED_GEMINI_MAX_RPM` | 14 | 분당 최대 교정 요청 수. 무료 한도(분당 15회)보다 낮게 둔다 |
| `TYPED_REWRITE_TIMEOUT_MS` | 2000 | 이 시간 안에 교정이 안 오면 원문을 입력한다 |
| `TYPED_REWRITE` | 없음 | `off`면 키가 있어도 교정을 끈다 |
| `TYPED_SAVE_AUDIO` | 없음 | 값이 있으면 녹음마다 마이크 음성을 `%APPDATA%\typed\recordings`에 WAV로 저장한다. 음성 인식 품질 비교용 |
ecordings`에 WAV로 저장한다. 음성 인식 품질 비교용 |

### Gemini 교정

`GEMINI_API_KEY`가 있으면 말을 멈출 때마다 그 문장을 Gemini에 보내 말버릇과 반복을 지우고, "세 시, 아니 네 시"처럼 말하다 고친 부분을 정리한 뒤 입력한다. "아니 그게 아니고 금요일"처럼 앞 문장을 고치는 말이면 앞 문장을 바꿔 쓴다. 이 경우에도 지우기와 같은 보호 조건을 따른다.

- 다섯 글자 미만의 짧은 말과 음성 명령은 교정하지 않는다.
- 교정이 실패하거나, 늦거나, 한도에 걸리면 원문 그대로 입력한다. 받아쓰기는 멈추지 않는다.
- 무료 티어로 보낸 문장은 Google 제품 개선에 쓰일 수 있다. 로그에는 문장 내용을 남기지 않고 글자 수와 시간만 남긴다.
- 목록 서식(줄바꿈)은 아직 하지 않는다. 채팅 입력창에서 줄바꿈이 전송으로 처리될 수 있어서 한 줄로 입력한다.

## 내려받아 쓰기 (빌드 없이)

1. GitHub Releases에서 `typed-<버전>-windows-amd64.zip`을 받아 원하는 폴더에 푼다.
2. `setup.cmd`를 더블클릭한다. Deepgram 키(필수)와 Gemini 키(선택)를 가려진 입력으로 받아 사용자 환경변수에 저장하고, 시작 메뉴 바로가기를 만든 뒤 typed를 실행한다. 로그인 시 자동 실행도 고를 수 있다.
3. 자세한 사용법은 묶음 안의 `시작하기.txt`에 있다.

exe는 Windows 10/11 기본 런타임만 쓰므로 Go나 GCC를 설치할 필요가 없다. 서명되지 않은 exe라 처음 실행할 때 SmartScreen 경고가 뜨면 "추가 정보 → 실행"을 누른다.

릴리스 묶음 만들기 (Go, GCC 필요):

```powershell
pwsh scripts/release.ps1 -Version v0.1.0
```

## 사전 요구사항 (직접 빌드할 때)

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
│   ├── capsule/      캡슐 이퀄라이저 그리기 (표시창, 트레이 아이콘)
│   ├── deepgram/     WebSocket client + handler
│   ├── dictation/    문장 단위 입력, 음성 명령, 교정 연결 지점
│   ├── display/      debug 콘솔 렌더러
│   ├── editor/       Windows 키 입력과 지우기 보호 장치
│   ├── hotkey/       글로벌 RCtrl hook + 사용자 키·클릭 감지
│   ├── input/        Windows SendInput
│   ├── overlay/      녹음 중 화면 하단 표시창
│   ├── session/      녹음 상태머신과 종료 계약
│   └── tray/         systray + 알림 + 상태 아이콘
├── context.md        유지보수자용 현재 컨텍스트
└── docs/archive/     과거 콘솔 단계 문서
```

## 문서 기준

- `README.md`: 사용자 기준 현재 동작
- `context.md`: 유지보수자 기준 현재 구현 컨텍스트
- `docs/archive/`: 과거 단계 문서 보관
- `docs/superpowers/`: 에이전트 계획/스펙 산출물
