# P0: API 키 누락 시 MessageBox Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** GUI 빌드에서 DEEPGRAM_API_KEY 누락 시 MessageBox로 사용자에게 안내한다.

**Architecture:** `cmd/typed/main.go`의 `validateAPIKey()` 에러 처리 블록에 `windows.MessageBox` 호출을 추가한다. 단일 파일 수정, 새 의존성 없음.

**Tech Stack:** Go, `golang.org/x/sys/windows` (이미 direct 의존성)

**Spec:** `docs/superpowers/specs/2026-03-21-p0-api-key-messagebox-design.md`

---

## File Structure

| 파일 | 변경 | 역할 |
|------|------|------|
| `cmd/typed/main.go` | Modify (lines 1-19, 80-87) | import 추가 + MessageBox 호출 |

---

### Task 1: import에 windows 패키지 추가 및 MessageBox 호출 구현

**Files:**
- Modify: `cmd/typed/main.go:1-19` (import 블록)
- Modify: `cmd/typed/main.go:80-87` (API key validation 블록)

- [ ] **Step 1: import 블록에 `golang.org/x/sys/windows` 추가**

`cmd/typed/main.go`의 import 블록에 추가:

```go
import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/nicewook/typed/internal/deepgram"
	"github.com/nicewook/typed/internal/display"
	"github.com/nicewook/typed/internal/hotkey"
	"github.com/nicewook/typed/internal/input"
	"github.com/nicewook/typed/internal/session"
	"github.com/nicewook/typed/internal/tray"
	"github.com/nicewook/typed/internal/typist"
)
```

- [ ] **Step 2: API key validation 블록에 MessageBox 호출 추가**

`cmd/typed/main.go` 80~87번 라인을 다음으로 교체:

```go
// API key validation
if err := validateAPIKey(); err != nil {
	log.Printf("error: %v", err)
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

- [ ] **Step 3: 빌드 확인**

Run: `go build ./cmd/typed/`
Expected: 빌드 성공, 에러 없음

- [ ] **Step 4: 커밋**

```bash
git add cmd/typed/main.go
git commit -m "feat: show MessageBox when DEEPGRAM_API_KEY is missing

GUI 빌드(-H windowsgui)에서 API 키 누락 시 조용히 종료되던 문제 해결.
windows.MessageBox로 한국어 안내 다이얼로그(설정 방법 + Deepgram 가입 URL) 표시."
```

---

### Task 2: 수동 검증

- [ ] **Step 1: API 키 없이 GUI 빌드 실행**

```bash
# 임시로 API 키 제거 후 GUI 빌드 실행
go build -ldflags "-H windowsgui" -o typed-test.exe ./cmd/typed/
# 환경변수 없는 상태에서 실행
cmd /c "set DEEPGRAM_API_KEY= && typed-test.exe"
```

Expected: MessageBox 표시 — 제목 "typed - 설정 오류", 본문에 3단계 안내 + Deepgram URL

- [ ] **Step 2: 확인 버튼 클릭 후 프로세스 종료 확인**

Expected: 확인 클릭 → 프로세스 즉시 종료

- [ ] **Step 3: debug 모드 검증**

```bash
cmd /c "set DEEPGRAM_API_KEY= && typed-test.exe -debug"
```

Expected: MessageBox 표시 + 콘솔에 `error: DEEPGRAM_API_KEY environment variable is not set` 출력

- [ ] **Step 4: 정상 실행 검증**

```bash
typed-test.exe
```

Expected: MessageBox 없이 트레이 아이콘 정상 표시

- [ ] **Step 5: 테스트 바이너리 정리**

```bash
rm typed-test.exe
```
