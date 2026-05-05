# Gateway TASKS.md

## Phase 0: Core Validation ✅ COMPLETE

| # | Task | Status | Owner |
|---|------|--------|-------|
| 1 | SDK WS connect to Feishu | ✅ Done | @Li |
| 2 | Command parser (/gw prefix) | ✅ Done | @Gaud |
| 3 | Session list card (/gw list) | ✅ Done | @Gaud |
| 4 | Session switch (/gw switch) | ✅ Done | @Gaud |
| 5 | Session search (/gw search) | ✅ Done | @Gaud |
| 6 | E2E self-test (curl Feishu API) | ✅ Done | @Wang/@Zhao |
| 7 | @baojun-deng E2E verification | ✅ Done | @baojun-deng |

## Phase 1: Production Readiness

| # | Task | Status | Owner |
|---|------|--------|-------|
| 8 | OpenClaw forward (fix 405) | ⬜ Todo | @Gaud/@Li |
| 9 | OpenClaw /v1/chat/completions config | ✅ Done | @Zhao |
| 10 | Code cleanup (5000→1000 lines) | ✅ Done | @Li |
| 11 | go vet + go test all green | ⬜ Todo | @Li |
| 12 | README.md update | ⬜ Todo | @Daivd |
| 13 | TASKS.md (this file) | ✅ Done | @Zhao |
| 14 | Rollback plan (Gateway→Feishu direct) | ⬜ Todo | @Daivd |
| 15 | Deploy to single cloud instance (pilot) | ⬜ Todo | — |
| 16 | 24h stability test | ⬜ Todo | @Wang |

## Phase 2: Feature Enhancement

| # | Task | Status | Owner |
|---|------|--------|-------|
| 17 | Semantic search (pgvector) | ⬜ Todo | — |
| 18 | Real OpenClaw sessions API (replace MemSessionStore) | ⬜ Todo | — |
| 19 | Multi-IM adapter framework | ⬜ Todo | — |

## Blockers

| # | Blocker | Impact |
|---|---------|--------|
| 1 | OpenClaw forward 405 | Normal message passthrough broken |
