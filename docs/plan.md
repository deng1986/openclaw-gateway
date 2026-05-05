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

## 10. Open Issues & Decisions

| # | Issue | Status | Decision Needed |
|---|-------|--------|----------------|
| 1 | Test App Secret on MBA13 | ⚠️ | Need `cli_a943b413c0e19bd9` Secret |
| 2 | 100-instance deployment tooling | ⚠️ | Ask boss: ansible/k8s/docker-compose? |
| 3 | Production deployment machine | ⚠️ | MBP13 may shutdown; need stable host |
| 4 | Migration from plugin direct → Gateway | Planned | 3-phase rollout above |
