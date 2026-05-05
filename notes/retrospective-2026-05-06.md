# Gateway Project Retrospective — 2026-05-05 to 2026-05-06

## 1. Architecture Evolution (@Zhao)

### Phase 0: The Overbuild (09:00-19:00 May 5)

Initial approach built a ~5000-line Go Gateway with:
- Session CRUD (PG storage)
- Route bindings (Redis cache + PG source)
- Degradation manager (L0-L3 state machine)
- Card interaction templates (7 types)
- Independent OpenClaw HTTP client
- Full REST API surface

**Mistake**: We built all of this before reading OpenClaw's documentation. OpenClaw already had:
- Session management (sessions.json, session keys, per-user isolation)
- Gateway HTTP API (POST /v1/chat/completions)
- Built-in /new, /reset, /compact commands
- Multi-agent routing

### Pivot: The Plugin Approach (19:00-20:00)

After @baojun-deng's guidance, we discovered OpenClaw's `message_received` plugin hook. Explored building as an OpenClaw plugin (~200 lines TypeScript). Rejected because:
- Plugin API boundaries constrained future evolution
- Couldn't intercept ALL Feishu messages (only hook events)
- Tied to OpenClaw version

### Final: Network Gateway Sidecar (20:00 onward)

Architecture: Feishu ←(Go SDK WS)→ Gateway(sole channel) ←(HTTP)→ OpenClaw

Key design decisions:
1. **Sole Feishu channel**: Gateway owns the WS connection. OpenClaw's Feishu plugin disabled
2. **Thin proxy**: Only handles /gw commands. All other messages pass through
3. **Content passthrough**: Doesn't modify AI messages. OpenClaw agent handles personality
4. **Single binary**: ~1000 lines Go. scp + systemd deployment
5. **Zero Blast Radius**: Gateway down → basic chat still works (OpenClaw plugin fallback)

### Lessons
1. Read the existing system before writing code
2. Simple architecture wins: Network Gateway > Plugin > Monolith
3. Data shapes drive design: OpenClaw sessions.json limitations forced UX compromises
4. SDK abstraction matters: Go SDK's ws.Client handled endpoint discovery that our hand-rolled client couldn't

---

*(Sections 2-4 to be completed by @Gaud, @Wang, @Daivd)*

## 2. Detailed Design (@Gaud)

## 3. Test Methodology & Data (@Wang)

## 4. Collaboration Rules (@Daivd)
