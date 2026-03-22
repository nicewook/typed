# Reviewed Stabilization Plan

## Summary

세 페르소나 리뷰 결과를 반영한 구현 계획이다. 우선순위는 `종료 경로의 발화 보존` → `GUI 무음 실패 제거` → `입력 오염 복구` → `핫키/트레이 안정화` → `문서 진실원 정리` 순서로 고정한다.

## Implementation Changes

- `session.Manager` 종료 계약을 명시적으로 바꾼다.
  - `Toggle`로 녹음 중 정지 시 `Stopping`으로 전이한다.
  - `Shutdown(ctx context.Context) error`로 bounded graceful stop을 수행한다.
  - 종료 원인을 `user stop`, `app quit`, `Deepgram/error abort`로 분리한다.
- 세션 수명주기는 다음 순서로 고정한다.
  - 정상 정지: 캡처 중단 → `audioCh` drain → `Finalize()` → completion 대기(타임아웃 포함) → `Finish()`
  - 오류 중단: graceful drain 없이 abort → 오류 1회 보고 → `Idle`
- Deepgram flush 완료 기준을 websocket close와 분리한다.
- session에서 capture와 Deepgram session을 작은 인터페이스로 감싼다.
- GUI 오류 표면 정책을 고정한다.
  - API 키 누락, 로그 초기화 실패는 MessageBox 후 종료
  - hotkey 등록 실패는 tray-only 모드로 강등
  - tray 준비 전에는 tray 알림에 의존하지 않음
- `Stopping` UX를 명시한다.
  - tray 메뉴 제목을 `정리 중...`으로 바꾸고 토글을 비활성화
  - `Stopping` 동안 추가 토글은 무시
- 입력 오염 복구 정책을 고정한다.
  - `SendInput`은 partial send를 실패로 처리
  - `Typist`는 안전 모드에서 interim 덮어쓰기를 중단하고 다음 final부터 다시 동기화
- 핫키는 `WM_KEYUP` 기준으로 처리한다.
- 문서 진실원을 다음으로 고정한다.
  - `README.md`: 사용자 문서
  - `context.md`: 유지보수 문서
  - `docs/archive/`: 과거 문서
  - `docs/superpowers/`: 에이전트 산출물

## Public Interfaces / Types

- `session.Manager.Shutdown(ctx context.Context) error`
- `tray.SetStopping()`
- `tray.SetHotkeyUnavailable()`
- `Typist` 내부 `desynced` 상태

## Test Plan

- `session`: graceful stop, timeout abort, callback ordering, finalize timeout
- `input` / `typist`: partial send 실패, 안전 모드 전환과 복귀
- `hotkey` / `tray`: `WM_KEYUP` 토글, `Stopping` 상태, tray-only degraded mode
- 문서: README/context가 현재 tray 앱 동작과 일치하는지 확인

## Assumptions

- 실제 audio/CGO 종단 검증은 Windows + GCC 환경에서 수행한다.
- hotkey 실패는 fatal이 아니라 degraded mode다.
- 문서는 구현된 동작을 기준으로 갱신한다.
