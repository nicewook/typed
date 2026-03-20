# typed

Go + Deepgram WebSocket 기반 윈도우 실시간 한국어 음성인식(STT) 콘솔 앱.

마이크에 말하면 콘솔에 실시간으로 텍스트가 출력된다.

## 사전 요구사항

- Windows 10/11 (x64)
- [Go 1.26+](https://go.dev/dl/)
- GCC (MinGW-w64) — CGO 빌드에 필요
- [Deepgram API 키](https://console.deepgram.com/)

### MinGW-w64 설치 (GCC)

```powershell
winget install BrechtSanders.WinLibs.POSIX.UCRT
```

## API 키 설정
ㅇ
### 1. Deepgram API 키 발급

1. https://console.deepgram.com/ 에서 회원가입
2. **API Keys** 메뉴에서 새 키 생성
3. 발급된 키를 복사

### 2. 환경변수 설정

**PowerShell (현재 세션만)**
```powershell
$env:DEEPGRAM_API_KEY = "your-api-key-here"
```

**PowerShell (영구 설정)**
```powershell
[Environment]::SetEnvironmentVariable("DEEPGRAM_API_KEY", "your-api-key-here", "User")
```

**CMD**
```cmd
set DEEPGRAM_API_KEY=your-api-key-here
```

## 빌드

```powershell
go build -o typed.exe ./cmd/typed/
```

## 실행

```powershell
.\typed.exe
```

- 마이크에 한국어로 말하면 콘솔에 실시간 텍스트 출력
- 중간 결과는 같은 줄에 덮어쓰기, 최종 결과는 줄바꿈으로 확정
- **Ctrl+C**로 종료

## 프로젝트 구조

```
typed/
├── cmd/typed/main.go            엔트리포인트
├── internal/
│   ├── audio/capture.go         malgo 마이크 캡처
│   ├── deepgram/
│   │   ├── client.go            Deepgram SDK 래퍼 (io.Writer)
│   │   └── handler.go           전사 결과 콜백 핸들러
│   └── display/console.go       콘솔 출력 포맷팅
└── docs/
    └── SPEC.md                  프로젝트 스펙
```
