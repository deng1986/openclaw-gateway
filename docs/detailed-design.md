# Gateway 详细设计

## 1. 模块划分

```
cmd/gateway/main.go              — 入口，组装模块，启动服务
internal/
  adapter/
    feishu/
      sdkws.go                   — Go SDK WS 客户端封装
      dispatcher.go              — 事件分发器（text/command/card）
      cmdhandler.go              — 命令路由（/gw list|switch|search）
      session_store.go           — 内存会话存储 + JSONL 预览
      session_store_test.go      — 单元测试（12 用例）
      cards_simple.go            — 飞书展示卡片构建器
    openclaw/
      forward.go                 — HTTP 转发客户端
      forward_test.go            — 转发单元测试（8 用例）
  config/
    config.go                    — 环境变量配置加载
  middleware/
    logger.go                    — 结构化日志中间件
scripts/
  setup-openclaw.sh              — MBP13 一键部署
  e2e-simulate.sh                — 自动化 E2E 测试
  seed-sessions.sh               — 50 会话压力种子
```

## 2. 核心数据流

### 消息进站（正常消息）
```
Feishu WS 推送 im.message.receive_v1
  → SDKWSClient.Start() 接收
  → EventDispatcher.handleMessage()
  → OnTextMessage handler (main.go 闭包)
  → forwardClient.Forward(ctx, sessionKey, text)
    → POST /v1/chat/completions {messages, x-openclaw-session-key}
  → wsClient.SendTextMessage(ctx, userID, reply)
  → 飞书用户收到回复
```

### 命令进站（/gw 命令）
```
Feishu WS 推送 im.message.receive_v1 (text starts with /gw)
  → EventDispatcher.handleCommand()
  → OnCommand handler (main.go 闭包)
  → ParseCommand(text) → {Type: CmdGw, Args: "list|switch <kw>|search <kw>"}
  → cmdRouter.Handle(ctx, parsed)
    → /gw list   → store.List() → BuildSessionListSimpleCard()
    → /gw switch → store.List() → fuzzy match → store.SetActiveKey() → BuildSwitchConfirmCard()
    → /gw search → store.List() → keyword match → BuildSearchResultCard()
  → reply = card JSON string
  → wsClient.SendMessage(ctx, userID, reply)
  → 飞书用户收到卡片
```

### 会话数据加载
```
store.List(ctx)
  → exec("openclaw", "sessions", "--json")
  → parse {sessions: [{key, sessionId, model, updatedAt, totalTokens}]}
  → sort by updatedAt descending (最新在前)
  → for each session:
      resolveSessionsDir() → ~/.openclaw/agents/main/sessions/
      readSessionPreview(sessionsDir/sessionId.jsonl)
        → scan ALL user messages
        → pick longest one (best preview quality)
        → truncate to 60 chars
  → cache in memory (s.sessions)
  → auto-set activeKey to first session if unset
```

## 3. 预览策略演进

| 版本 | Commit | 策略 | 覆盖率 |
|------|--------|------|--------|
| v1 | 8f3e471 | 首条用户消息 ≥15 字 | ~8%（41/51 被滤掉） |
| v2 | 2b404dd | 全扫描取最长 ≥10 字 | ~25% |
| v3 | 9231bcf | 全扫描取最长，无阈值 | ~90%（46/51） |

**v3 的关键设计决策**：去掉长度阈值是因为中文信息密度高——"分析Q2数据"（6字）比"hello world this is a test message"（35字节）更有信息量。按字数过滤对中文不公。

**仍无预览的 5/51**：这些会话的 JSONL 中确实没有用户消息（可能是系统会话、仅含 tool_use 的会话、或者文件损坏）。

## 4. 卡片显示设计

**格式**：Feishu Message Card JSON (`config.wide_screen_mode: true`)

```
┌─────────────────────────────────┐
│ 会话列表 (共 51 个)    [blue]   │
├─────────────────────────────────┤
│ ● 会话 #1 · 5/6 00:10           │ ← 活跃会话高亮
│ _帮我分析Q2营销数据ROI最高的…_   │ ← 预览斜体
│                                 │
│   会话 #2 · 5/5 23:45           │
│ _解释Transformer架构的核心原理_  │
│                                 │
│   ... (最多 100 个)              │
├─────────────────────────────────┤
│ /gw switch 切换 · /gw search 搜索│
└─────────────────────────────────┘
```

**不显示的内容**：
- "0 条消息" — 永远不会出现
- 模型名称 — 老板要求默认不显示
- 原始 UUID — 代之以 "会话 #N · HH:MM" 格式

## 5. /debug/simulate 测试端点

**设计目的**：无飞书 WS 依赖的自动化测试入口。

```
POST 127.0.0.1:18082/debug/simulate
{
  "user": "test-user",     // 可选，默认 test-user
  "text": "/gw list",      // 消息内容
  "key": "session-key"     // 可选，覆盖 activeKey（per-session 种子）
}
→ {
  "reply": "<card JSON or AI text>",
  "error": "..."           // 仅在出错时出现
}
```

**链路**：ParseCommand → cmdRouter (if /gw) / forwardClient (else) → reply JSON

**不经过**：飞书 WS、feishu.SendMessage——纯逻辑链路。

## 6. 已知技术债

| 项目 | 优先级 | 说明 |
|------|--------|------|
| WS 重连监控 | P1 | 当前只有指数退避重连，无告警 |
| 消息去重/队列 | P1 | 并发消息可能乱序，无 FIFO 保证 |
| 卡片滚动/分页 | P2 | maxShow=100 够用但非正式方案 |
| Per-user 会话隔离 | P2 | 当前所有用户共享 activeKey |
| Sessions API 替代 CLI | P2 | `openclaw sessions --json` 走 subprocess，慢且脆弱 |
| Cron 定时压测 | P3 | 凌晨自动跑 50 会话，早上看报告 |

## 7. Session Key 格式解析

```
agent:<agent-type>:<provider>:<uuid>
  例: agent:main:openai:df814f59-4037-414a-8cd2-0995174d2544

main                  → 默认会话
agent:main:bailian:*  → 百炼模型
agent:slock:openai:*  → Slock OpenAI 会话
dm:<peer>             → DM 会话
subagent:<name>       → 子代理会话
<platform>#<channel>  → 平台频道（如 slock#general）
```
