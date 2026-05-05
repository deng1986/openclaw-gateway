# OpenClaw Gateway — Scheme & Deployment Plan

## 1. Overall Architecture

```
飞书 ←(Go SDK WS, sole inbound)→ Gateway(独立二进制) ←(HTTP)→ OpenClaw
                                      │
                                ┌─ /命令 → 会话管理
                                └─ 其他 → 透传 → OpenClaw HTTP API
```

- **Gateway** takes over Feishu WS connection (sole inbound channel)
- **OpenClaw** Feishu plugin stays for outbound (REST API sends replies/cards)
- Gateway is thin (~500 lines Go): command filter + passthrough forward
- OpenClaw already handles: session storage, conversation memory, AI inference

## 2. Gateway Capability Matrix

| Capability | Gateway | OpenClaw |
|-----------|---------|----------|
| Feishu WS connection | ✅ Go SDK ws.Client | — (plugin off for inbound) |
| Command parsing (/list, /switch, etc.) | ✅ | — |
| Session list/search | ✅ Queries OpenClaw sessions API | Stores sessions.json |
| Message passthrough | ✅ Forwards non-command messages | Processes & replies |
| Card reply (text/cards) | ✅ Sends via Feishu REST API | Also sends via plugin |
| File/Image handling | — (passthrough) | ✅ |
| AI inference | — | ✅ |
| Session memory injection | — | ✅ |
| Degradation/fallback | ✅ Health check + restart | — |

## 3. Command Specifications

| Command | Input | Action | Output |
|---------|-------|--------|--------|
| `/list` | — | Query OpenClaw sessions API → list | Card with session names + dates |
| `/switch <关键词>` | partial name | Match session → set active key | Confirmation card |
| `/search <关键词>` | keyword | Fuzzy match session names | Card with matching sessions |
| `/new <名称>` | name | Create named session via OpenClaw API | Confirmation card |
| `/help` | — | — | Card listing all commands |

## 4. Message Processing Flow

```
Inbound: 飞书 WS event → Gateway receives
  ├─ Is it a / command?
  │   ├─ Yes → Process command → Send response card via Feishu REST
  │   └─ No  → Forward as-is to OpenClaw HTTP API
  │            → OpenClaw processes → Sends reply via its own plugin

Outbound: OpenClaw → (plugin REST) → Feishu
          Gateway → (REST) → Feishu (for command responses)
```

## 5. Test Deployment Plan

### Phase 0: Local E2E (MBA13, today)

| Component | Location | How |
|-----------|----------|-----|
| Test Feishu Bot | Feishu Platform | `cli_a943b413c0e19bd9` |
| Gateway | MBA13 local | `go build && ./gateway` |
| OpenClaw | MBA13 local | Existing instance, port 18789 |

**Test Flow (10 steps):**
1. `go build` → binary
2. Start Gateway → WS connects to Feishu
3. Feishu URL verification → WS handshake OK
4. `/help` → returns command list card
5. `/new test-session` → creates named session
6. `/list` → shows all sessions
7. `/switch test` → switches to target session
8. `/search test` → fuzzy search
9. Normal message → OpenClaw responds normally
10. Kill & restart Gateway → auto-reconnect

### Phase 1: Single Pilot (1 user)

- Deploy Gateway binary to one colleague's OpenClaw container
- Change their Feishu bot callback to point to Gateway
- Monitor for 1 week

### Phase 2: Full Rollout (100 users)

- Scripted deployment (`scp` + `systemd`)
- Each OpenClaw container gets a Gateway sidecar
- Batch rollout: 10 → 50 → 100

## 6. Production Deployment

```
OpenClaw Container
├── openclaw (HTTP API :18789)
├── gateway (WS client :8080, systemd Restart=always)
└── shared .env (APP_ID, APP_SECRET, OPENCLAW_URL=http://localhost:18789)
```

- Gateway binary: ~15MB Go, compiled for Linux amd64
- Deployment: `scp gateway user@host:/opt/gateway/ && systemctl restart gateway`
- Config: environment variables from `.env` (gitignored)
- Recovery: `Restart=always`, health check `/healthz` every 10s

## 7. Failure Recovery

| Scenario | Impact | Recovery |
|----------|--------|----------|
| Gateway process crash | No session commands, no message forwarding | systemd auto-restart in <1s |
| Gateway can't reach OpenClaw | Gateway returns error card to user | Retry logic, alert via /healthz |
| Feishu WS disconnect | Gateway auto-reconnects (SDK built-in) | Exponential backoff, max 30s |
| MBP13/MBA13 shutdown | Gateway unavailable | Deploy to stable cloud host |
| OpenClaw unavailable | All messages fail | Gateway returns friendly error card |

## 8. Upgrade Impact Matrix

| Upgrade | Affects Gateway? | Mitigation |
|---------|-----------------|------------|
| Feishu API change | No (Go SDK absorbs) | `go get -u` SDK update |
| OpenClaw version upgrade | No (HTTP API is stable contract) | Verify `/v1/chat/completions` compatibility |
| Gateway self-upgrade | No impact on Feishu or OpenClaw | Independent binary replace + restart |
| Feishu plugin upgrade | No (Gateway doesn't use plugin) | N/A |

## 9. Evolution Roadmap

```
Phase 1 (now):    /list, /switch, /search, /new, /help
Phase 2 (3mo):    Semantic search (pgvector), session summaries
Phase 3 (6mo):    Multi-IM adapter (WeChat, DingTalk)
Phase 4 (1yr):    Cross-instance session sharing, team sessions
```

## 10. Test Environment Setup (Detailed)

### Machine
- **MBP13** (MacBook Pro, does not shut down per @baojun-deng)
- All test components run in Docker containers — fully isolated from host
- Gateway: Go binary compiled from `~/ai/gateway/`
- OpenClaw: v4.8 in Docker container
- `docker compose down` removes everything, zero host impact

### OpenClaw Version Alignment
- Test environment OpenClaw: **v4.8** (per @baojun-deng)
- Local MBA13 OpenClaw: currently v2026.2.26, needs upgrade
- @baojun-deng will upgrade his local OpenClaw to latest, then deploy to test env
- We align MBA13 OpenClaw to same version for testing

### Environment Components

| Component | How | Status |
|-----------|-----|--------|
| OpenClaw | Install/upgrade on MBA13 | ⚠️ Need v4.8 |
| Gateway | `go build ./cmd/gateway/` | ✅ Ready |
| PG + Redis | Docker Compose | ✅ Running |
| Feishu Test Bot | `cli_a943b413c0e19bd9` | ✅ Configured |
| Secret | In MBA13 `.env` | ⚠️ Need to verify |

### Setup Steps
1. Upgrade MBA13 OpenClaw to v4.8
2. Start PG + Redis: `docker compose up -d`
3. Build Gateway: `go build -o gateway ./cmd/gateway/`
4. Configure `.env` with test bot credentials
5. Start Gateway: `./gateway`
6. Verify WS connection to Feishu
7. Verify OpenClaw HTTP API reachable: `curl localhost:18789/health`
8. Run 10-step test flow (Section 5)

### Validation Checklist
- [ ] Feishu WS handshake OK
- [ ] `/help` returns command card
- [ ] `/new test` creates session
- [ ] `/list` shows sessions
- [ ] `/switch test` switches session
- [ ] `/search test` finds sessions
- [ ] Normal message → OpenClaw responds
- [ ] Gateway restart → auto-reconnect
- [ ] OpenClaw restart → Gateway recovers

## 11. Test Cases

### Category A: WS Connection

| # | Test Case | Steps | Expected |
|---|-----------|-------|----------|
| A1 | WS handshake | Start Gateway with test App ID/Secret | Log: "ws connected" |
| A2 | WS auto-reconnect | Kill Feishu WS connection | Gateway reconnects within 30s |
| A3 | Invalid credentials | Start with wrong Secret | Log: "auth failed", Gateway exits |
| A4 | Token refresh | Let token expire (2h) | Gateway auto-refreshes, no message loss |

### Category B: Command Processing

| # | Command | Input | Expected |
|---|---------|-------|----------|
| B1 | `/help` | — | Returns help card with 5 commands |
| B2 | `/new 测试` | session name | Creates session, returns confirm card |
| B3 | `/new` (no name) | — | Returns error card: "请提供会话名称" |
| B4 | `/list` | — | Returns session list card |
| B5 | `/list` (no sessions) | — | Returns "暂无会话" card |
| B6 | `/switch 测试` | exact match | Switches, returns confirm card |
| B7 | `/switch 测` | partial match | Returns matched session card |
| B8 | `/switch xxx` | no match | Returns "未找到" error card |
| B9 | `/search 测试` | keyword | Returns matching sessions card |
| B10 | `/search xyz` | no match | Returns "无结果" card |

### Category C: Message Passthrough

| # | Test Case | Steps | Expected |
|---|-----------|-------|----------|
| C1 | Normal text message | Send "你好" | OpenClaw responds normally |
| C2 | Message after /switch | /switch → send message | Response uses switched session context |
| C3 | Long message | Send 1000-char message | Forwarded intact to OpenClaw |
| C4 | Special characters | Send emoji, markdown | Forwarded intact |
| C5 | Rapid messages | Send 5 messages quickly | All forwarded, no drops |

### Category D: Error Handling

| # | Scenario | Expected |
|---|----------|----------|
| D1 | OpenClaw unreachable | Gateway returns error card |
| D2 | OpenClaw returns 500 | Gateway returns error card with details |
| D3 | OpenClaw slow (>30s) | Gateway returns timeout card |
| D4 | Feishu send fails | Gateway logs error, retries |
| D5 | Concurrent /list + messages | No race condition, both complete |

### Category E: Session State

| # | Test Case | Expected |
|---|-----------|----------|
| E1 | /switch persists across messages | Subsequent messages use new session |
| E2 | /switch persists across Gateway restart | Session key recoverable from OpenClaw |
| E3 | Multiple /switch in sequence | Each switch takes effect immediately |
| E4 | /new then /switch back | Can return to previous session |

### Category F: Card Rendering

| # | Card | Validation |
|---|------|-----------|
| F1 | Help card | 5 commands listed, formatting correct |
| F2 | List card (with sessions) | Names, dates, counts displayed |
| F3 | List card (empty) | "暂无会话" shown |
| F4 | Switch confirm card | Session name, ID, message count |
| F5 | Switch error card | "未找到" with suggestions |
| F6 | New session card | Session name, ID, creation time |
| F7 | Search results card | Matching sessions with previews |

**Total: 35 test cases across 6 categories**

## 12. Open Issues & Decisions

| # | Issue | Status | Decision Needed |
|---|-------|--------|----------------|
| 1 | Test App Secret on MBA13 | ⚠️ | Need `cli_a943b413c0e19bd9` Secret on MBA13 |
| 2 | OpenClaw v4.8 install on MBA13 | ⚠️ | @baojun-deng to provide upgrade method |
| 3 | 100-instance deployment tooling | ⚠️ | Ask boss: ansible/k8s/docker-compose? |
| 4 | Production deployment machine | ⚠️ | MBP13 may shutdown; need stable host |
| 5 | Migration from plugin direct → Gateway | Planned | 3-phase rollout above |
