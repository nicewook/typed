# 프로젝트 명: Go-Deepgram 윈도우 실시간 STT 애플리케이션

## 1. 프로젝트 개요
본 프로젝트는 Golang을 기반으로 윈도우 환경에서 구동되는 실시간 음성 인식(STT) 애플리케이션을 개발하는 것을 목표로 한다. 사용자의 마이크 입력 오디오를 실시간으로 캡처하여 Deepgram WebSocket API로 전송하고, 변환된 텍스트를 즉각적으로 화면에 출력한다.

## 2. 기술 스택 (Tech Stack)
* **언어:** Golang (Go 1.26 필수)
* **운영체제:** Windows 10 / 11 (x64 기반)
* **핵심 API:** Deepgram Streaming API (WebSocket 기반)
* **주요 라이브러리:**
  * **오디오 캡처:** `github.com/gen2brain/malgo` (MiniAudio Go 바인딩 - 윈도우 마이크 접근용)
  * **WebSocket 통신:** `github.com/gorilla/websocket`
  * **Deepgram SDK (선택):** `github.com/deepgram/deepgram-go-sdk`

## 3. 시스템 아키텍처 및 데이터 흐름
1. **[Input]** `malgo` 라이브러리가 윈도우 기본 마이크 시스템에 접근하여 오디오 스트림(16kHz, 16bit, Mono)을 캡처.
2. **[Transport]** 캡처된 Raw Audio Chunk(바이트 배열)를 `gorilla/websocket`을 통해 Deepgram 서버로 지속 전송.
3. **[Processing]** Deepgram의 `Nova-2` 모델이 실시간으로 한국어 음성을 텍스트로 추론.
4. **[Output]** Deepgram 서버에서 반환되는 JSON 포맷의 결과를 파싱하여 콘솔(또는 UI)에 텍스트로 출력.

## 4. Deepgram API 연동 규격
* **Protocol:** WebSocket (`wss://`)
* **Endpoint:** `wss://api.deepgram.com/v1/listen`
* **Query Parameters:**
  * `model=nova-2` (현재 가장 빠르고 정확한 다국어 모델)
  * `language=ko` (한국어 지정)
  * `encoding=linear16` (Raw PCM 오디오 인코딩)
  * `sample_rate=16000` (16kHz 샘플링 레이트)
  * `channels=1` (모노 채널)
  * `interim_results=true` (말하는 도중에도 실시간 중간 결과 수신)
* **Header:**
  * `Authorization: Token {YOUR_DEEPGRAM_API_KEY}`

## 5. 핵심 기능 요구사항 (MVP)
1. **마이크 장치 초기화:** 앱 실행 시 윈도우의 기본 마이크 장치를 자동으로 인식하고 연결해야 한다.
2. **실시간 스트리밍:** 마이크로 입력되는 소리를 지연 시간(Latency) 최소화 상태로 Deepgram 서버에 스트리밍해야 한다.
3. **자막 출력 포맷팅:**
   * `Is_final=false` (중간 결과): 회색 글씨 또는 덮어쓰기 형태로 출력.
   * `Is_final=true` (최종 문장 완성): 흰색 글씨 및 줄바꿈(`\n`)을 적용하여 출력.
4. **Graceful Shutdown:** `Ctrl+C` 입력 시 마이크 스트림을 안전하게 닫고 WebSocket 연결을 정상 종료해야 한다.

## 6. 개발 단계별 마일스톤

### Phase 1: API 연동 및 환경 구성
* Deepgram 회원가입 및 API 키 발급.
* Go 프로젝트 초기화 (`go mod init`).
* 로컬의 `.mp3` 또는 `.wav` 파일을 Deepgram REST API로 전송하여 텍스트를 받아오는 기초 테스트(API 정상 작동 확인).

### Phase 2: 마이크 오디오 캡처 구현
* `malgo` 라이브러리 설치 및 윈도우 환경 빌드 테스트. (※ CGO를 사용하므로 윈도우용 GCC 컴파일러인 TDM-GCC 또는 MSYS2 MinGW-w64 설치 필요)
* 마이크에서 16kHz, 16bit PCM 형식으로 오디오 데이터를 버퍼(Buffer)에 담아오는 기능 구현.

### Phase 3: WebSocket 실시간 연동
* Phase 2에서 만든 오디오 버퍼를 Phase 1의 API에 WebSocket으로 전송.
* Deepgram에서 내려오는 비동기 JSON 응답을 파싱하는 Go 루틴(Goroutine) 작성.
* 동시성 제어(채널, WaitGroup 활용)를 통한 안정적인 양방향 통신 구현.

### Phase 4: 최적화 및 빌드
* 네트워크 단절 시 재연결 로직 추가.
* `go build -ldflags "-H=windowsgui"` 등의 옵션을 활용한 윈도우 실행 파일(`.exe`) 단일 빌드.

## 7. 예외 처리 및 제약 사항
* **오디오 장치 오류:** 마이크가 연결되어 있지 않거나 권한이 없는 경우, 명확한 에러 메시지를 콘솔에 출력하고 앱을 종료한다.
* **네트워크 지연/단절:** 오프라인 상태이거나 방화벽으로 인해 WebSocket 연결이 차단된 경우를 대비한 타임아웃 처리가 필요하다.
* **CGO 빌드 종속성:** 개발 및 빌드 환경에는 반드시 C 컴파일러(MinGW)가 세팅되어 있어야 한다. (배포되는 `.exe` 파일은 독립 실행 가능)