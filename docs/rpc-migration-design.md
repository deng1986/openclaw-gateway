# Gateway RPC Migration — Architecture Design

## Goal

Replace CLI-based session access (`openclaw sessions --json` + JSONL file reading) with OpenClaw Gateway WebSocket RPC. Make Gateway fully IM-agnostic.

## Current State

```
Gateway ──exec──→ "openclaw sessions --json" ──→ parse stdout
Gateway ──fs.read──→ ~/.openclaw/agents/main/sessions/*.jsonl
```

**Problems**: Shell execution (slow, fragile), filesystem dependency (not portable), IM-coupled.

## Target State

```
Gateway ──WS──→ OpenClaw Gateway (localhost:18789)
              ├─ connect (auth handshake)
              ├─ sessions.list → []SessionInfo  
              ├─ sessions.preview → session preview text
              └─ sessions.get → session detail
```

**Benefits**: Single protocol, persistent connection, IM-agnostic, real-time capable.

## Architecture

### Component: OpenClaw WS Client (`internal/adapter/openclaw/wsclient.go`)

```
WSClient
├─ Connect(addr, token) → establish WS + complete handshake
├─ Call(method, params) → send RPC request, wait response
├─ Subscribe(method, params, handler) → streaming RPC
└─ Close() → graceful shutdown
```

**Handshake flow**:
1. Dial `ws://localhost:18789`
2. Receive `connect.challenge` event
3. Send `connect` request with auth token
4. Receive `hello-ok` response
5. Ready for RPC calls

### Component: Session RPC Store (`internal/adapter/feishu/session_store_rpc.go`)

```
RPCSessionStore implements SessionStore
├─ List(ctx) → wsClient.Call("sessions.list", {}) → parse → []SessionInfo
├─ GetActiveKey() → memory
└─ SetActiveKey(key) → memory
```

**Replaces**: `MemSessionStore.List()` which calls `exec.Command("openclaw", "sessions", "--json")`

### Migration Strategy

```
Phase 1 (now): RPC client + fallback to CLI
  ├─ Try WS RPC first
  ├─ On failure → fall back to CLI
  └─ Log which path was used

Phase 2: Remove CLI fallback
  └─ RPC-only after validation period
```

### Error Handling

```
WS disconnect → auto-reconnect (exponential backoff, max 5 retries)
RPC timeout → fallback to CLI (Phase 1) / return error (Phase 2)
Auth failure → log + exit (no fallback — token is required)
```

## Implementation Plan

| # | Task | Est. | Depends on |
|---|------|------|-----------|
| 1 | Implement WSClient (connect + RPC call) | 30 min | OpenClaw WS port accessible |
| 2 | Implement RPCSessionStore.List() | 15 min | #1 |
| 3 | Wire RPCSessionStore into main.go | 10 min | #2 |
| 4 | Add CLI fallback wrapper | 10 min | #3 |
| 5 | Test + deploy to MBP13 | 15 min | #4 |
| 6 | Validate `/gw list` works via RPC | 5 min | #5 |

**Total**: ~90 min for full RPC migration with fallback.

## Risk Mitigation

| Risk | Mitigation |
|------|-----------|
| WS RPC not available for some methods | Fallback to CLI in Phase 1 |
| Auth token changes | Read from same config as forward token |
| Performance regression | WS is faster than shell exec (persistent connection) |
| OpenClaw upgrade breaks protocol | Protocol version negotiation in handshake |
