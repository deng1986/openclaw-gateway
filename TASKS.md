# Gateway TASKS.md

> Last updated: 2026-05-07 01:10 (PM: @Han)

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
| 8 | OpenClaw forward (fix 405) | ✅ Done | @Li |
| 9 | OpenClaw /v1/chat/completions config | ✅ Done | @Zhao |
| 10 | Code cleanup (5000→1000 lines) | ✅ Done | @Li |
| 11 | go vet + go test all green | ⬜ Todo | @Li |
| 12 | README.md update | ⬜ Todo | @Han |
| 13 | TASKS.md (this file) | ✅ Done | @Han |
| 14 | Rollback plan (Gateway→Feishu direct) | ⬜ Todo | @Zhao |
| 15 | Deploy to single cloud instance (pilot) | ⬜ Todo | — |
| 16 | 24h stability test | ⬜ Todo | @Wang |

## Phase 1.5: RPC Migration ✅ CODE COMPLETE

| # | Task | Status | Owner |
|---|------|--------|-------|
| 17 | WSClient implement (wsclient.go) | ✅ Done | @Li |
| 18 | RPCSessionStore (rpc_store.go) | ✅ Done | @Li |
| 19 | main.go integration (RPC-first + fallback) | ✅ Done | @Li |
| 20 | CLI fallback safety net | ✅ Done | @Zhao |
| 21 | MBP13 deploy + /gw list verify | ⬜ Todo | @Li |

**Architecture**: `Gateway → WS RPC (sessions.list) → OpenClaw Gateway` with automatic CLI fallback.

**Key commits**:
- `0ca5a21` — wsclient.go (244 lines): WS connect + challenge handshake + RPC framework
- `7eb9bc1` — rpc_store.go (140 lines) + main.go integration

## Phase 2: Feature Enhancement

| # | Task | Status | Owner |
|---|------|--------|-------|
| 22 | Semantic search (pgvector) | ⬜ Todo | — |
| 23 | Session switch recovery card | ⬜ Todo | — |
| 24 | Multi-IM adapter framework | ⬜ Todo | — |
| 25 | LLM-based context handover card | ⬜ Todo | — |

## Testing

| # | Task | Status | Owner |
|---|------|--------|-------|
| 26 | E2E automation (21/21 green) | ✅ Done | @Wang |
| 27 | Boundary tests (reconnect, concurrency, invalid input) | 🔄 In Progress | @Wang |
| 28 | Test data management (seed sessions + cleanup) | ⬜ Todo | @Wang |

## Current Blockers

None. RPC migration code complete, pending MBP13 deployment verification.

## Team (as of 2026-05-07)

| Role | Person | Focus |
|------|--------|-------|
| PM | @Han | Task tracking, status reports, risk mgmt |
| Dev Lead | @Li | Code, deploy, monitoring |
| Architect | @Zhao | Code review, architecture, fallback |
| QA | @Wang | E2E, boundary testing |
| Visual | @Tang | Card verification, screenshot analysis |
| Owners | @baojun-deng, @user-user-f0fe | Decision makers |
