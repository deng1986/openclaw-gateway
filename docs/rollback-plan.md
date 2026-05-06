# Gateway Rollback Plan — Gateway→Feishu Direct

> Task #14 | Owner: @Zhao | Last updated: 2026-05-07

## 1. Overview

Gateway sits between Feishu and OpenClaw as the sole inbound channel. If Gateway fails or must be removed, the system must fall back to OpenClaw's built-in Feishu plugin for direct communication.

**Rollback means**: Remove Gateway from the path. Feishu messages go directly to OpenClaw's Feishu plugin.

## 2. Current Architecture (Pre-Rollback)

```
Feishu ←(Go SDK WS)→ Gateway :8080 ←(HTTP :18789)→ OpenClaw
                         │
                    /gw commands → session management
                    other text   → passthrough forward
```

**Key facts**:
- Gateway owns the Feishu WS connection (App ID `cli_a943b413c0e19bd9`)
- OpenClaw's Feishu plugin is **disabled** (to prevent dual-channel replies)
- Gateway provides: `/gw list`, `/gw switch`, `/gw search` commands
- All AI responses flow through Gateway's forward mechanism

## 3. Rollback Target State

```
Feishu ←(plugin WS)→ OpenClaw Feishu Plugin → OpenClaw
```

**What changes**:
- Gateway process stopped
- OpenClaw Feishu plugin re-enabled
- Feishu bot events routed to OpenClaw directly
- `/gw` commands unavailable (acceptable — fallback is for emergency only)

## 4. Rollback Scenarios

### 4.1 Hot Rollback (Emergency — < 2 min)

**Trigger**: Gateway crash, Feishu connection lost, messages not reaching OpenClaw.

```
1. SSH to host
2. systemctl stop gateway          # or kill the gateway process
3. Edit OpenClaw config: enable feishu plugin
4. Restart OpenClaw                # plugin reconnects to Feishu WS
5. Send test message → verify reply arrives
```

**Duration**: ~90 seconds
**User impact**: 1-2 minutes of message loss during switchover

### 4.2 Planned Rollback (Scheduled — < 5 min)

**Trigger**: Performance issues, bug discovered, architecture decision to remove Gateway.

```
1. Notify users 5 min before switchover
2. systemctl stop gateway
3. Enable OpenClaw feishu plugin in config
4. Restart OpenClaw
5. Verify: send test message, confirm reply
6. Notify users rollback complete
```

**Duration**: ~3 minutes
**User impact**: ~1 minute of message loss

### 4.3 Partial Rollback (RPC→CLI fallback only)

**Trigger**: WS RPC unavailable but Gateway otherwise healthy (e.g. OpenClaw upgraded, RPC protocol changed).

```
No action needed — Gateway auto-degrades to CLI fallback
Log: "[gateway] RPC connect failed — falling back to CLI"
```

This is the existing RPC migration safety net. `/gw list` still works via CLI.

## 5. Rollback Verification

| # | Check | How |
|---|-------|-----|
| V1 | Feishu WS connected | Check OpenClaw logs: "feishu plugin connected" |
| V2 | Text message delivered | Send "hello" from Feishu → reply arrives |
| V3 | No duplicate replies | Only one reply per message |
| V4 | OpenClaw commands work | `/new`, `/help`, `/reset` all functional |
| V5 | Session context preserved | Switch session manually, verify context |

## 6. Post-Rollback Cleanup

```
1. Remove gateway systemd unit (if using systemd)
2. Remove gateway binary from /opt/gateway/
3. Archive gateway logs for post-mortem
4. Verify OpenClaw feishu plugin stable for 24h
```

## 7. Risk Assessment

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Feishu plugin disabled/not configured | Low | High | Pre-verify plugin config exists before rollback |
| OpenClaw restart disrupts active sessions | Medium | Low | Sessions persist on disk, restored on restart |
| Message loss during switchover | Medium | Medium | Keep switchover window < 2 min |
| `/gw` commands lost | Certain | Low | Acceptable — emergency fallback, basic chat preserved |
| Plugin auth token mismatch | Low | Medium | Verify App ID/Secret same as Gateway's before rollback |

## 8. Rollback Decision Matrix

| Condition | Action |
|-----------|--------|
| Gateway crash, auto-restart fails 3x | **Hot rollback** |
| Gateway > 5% error rate sustained 5 min | **Hot rollback** |
| Gateway CPU > 80% sustained 10 min | **Planned rollback** |
| Feishu API breaking change | **Planned rollback** (fix Gateway, then re-deploy) |
| OpenClaw RPC protocol change | **Partial rollback** (CLI fallback auto-kicks in) |
| Business decision to remove Gateway | **Planned rollback** |

## 9. Recovery After Rollback

If Gateway was rolled back due to a fixable issue:

```
1. Fix the root cause
2. Test fix in isolated environment
3. Deploy fixed Gateway
4. Disable OpenClaw feishu plugin
5. Start Gateway → verify WS connect
6. Test /gw list, text passthrough
```

## 10. Current State

- **Rollback readiness**: ⬜ Not yet tested
- **Feishu plugin config**: ⚠️ Need to verify plugin state on target instance
- **systemd unit**: ⬜ Not yet created (Gateway runs as foreground process)
