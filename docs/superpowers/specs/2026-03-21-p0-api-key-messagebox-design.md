# P0: API 키 누락 시 MessageBox 표시

## 문제

`DEEPGRAM_API_KEY` 환경변수 없이 실행하면 `log.Printf` + `os.Exit(1)`로 종료된다.
GUI 빌드(`-H windowsgui`)에서는 콘솔이 없어 사용자가 앱이 왜 안 뜨는지 알 수 없다.

## 해결

`cmd/typed/main.go`의 API 키 검증 실패 시 `os.Exit(1)` 전에 `MessageBoxW`를 호출하여 한국어 안내 다이얼로그를 표시한다.

## 설계

### 접근 방식

`main.go`에서 `user32.dll`의 `MessageBoxW`를 직접 호출한다.
별도 유틸 함수 추출 없이 호출부에 인라인 — 현재 이 함수가 필요한 곳이 한 곳뿐이므로 YAGNI 원칙 적용.

### MessageBox 내용

- **제목:** `typed - 설정 오류`
- **본문:**
  ```
  DEEPGRAM_API_KEY 환경변수가 설정되지 않았습니다.

  1. https://console.deepgram.com 에서 계정을 생성하세요
  2. API 키를 발급받으세요
  3. 시스템 환경변수에 DEEPGRAM_API_KEY를 추가한 뒤 다시 실행해주세요
  ```
- **플래그:** `MB_OK | MB_ICONERROR` (확인 버튼 + 에러 아이콘)

### 구현 위치

`cmd/typed/main.go` 80~87번 라인 — `validateAPIKey()` 에러 처리 블록:

```go
// API key validation
if err := validateAPIKey(); err != nil {
    log.Printf("error: %v", err)
    // MessageBoxW 호출 (GUI 모드에서 사용자에게 에러 표시)
    title, _ := windows.UTF16PtrFromString("typed - 설정 오류")
    msg, _ := windows.UTF16PtrFromString("DEEPGRAM_API_KEY 환경변수가 설정되지 않았습니다.\n\n" +
        "1. https://console.deepgram.com 에서 계정을 생성하세요\n" +
        "2. API 키를 발급받으세요\n" +
        "3. 시스템 환경변수에 DEEPGRAM_API_KEY를 추가한 뒤 다시 실행해주세요")
    windows.MessageBox(0, msg, title, windows.MB_OK|windows.MB_ICONERROR)
    if *debug {
        fmt.Fprintf(os.Stderr, "error: %v\n", err)
    }
    os.Exit(1)
}
```

### 의존성

- `golang.org/x/sys/windows` — 이미 direct 의존성 (`internal/tray`에서 사용 중), go.mod 변경 불필요
- 새 외부 의존성 없음

### 영향 범위

- 수정 파일: `cmd/typed/main.go` 1개
- 기존 동작 변경 없음 — MessageBox 닫은 후 기존과 동일하게 `os.Exit(1)`
- `-debug` 모드에서도 MessageBox 표시 (콘솔 출력은 유지)

### 검증

1. `DEEPGRAM_API_KEY` 없이 GUI 빌드 실행 → MessageBox 표시 확인
2. 확인 버튼 클릭 → 프로세스 종료 확인
3. `-debug` 모드에서 실행 → MessageBox + 콘솔 출력 모두 확인
4. 정상 API 키 설정 시 → 기존과 동일하게 트레이 아이콘 표시
