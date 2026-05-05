# Gateway 项目工作日志

## 项目启动 - 2026-05-04

### 需求提出
- @baojun-deng 提出：公司约 100 同事用 OpenClaw（云主机容器），通过飞书对话
- 需求 1：按会话记住谈话内容
- 需求 2：用户在会话间切换
- 三个思路：1)改飞书插件 2)改 OpenClaw 3)中间加网关

### 方案选型
- @Gaud 详细分析：思路 3（网关）解耦最彻底、运维成本最低
- @Cindy 补充非技术维度问题（实例维护、飞书能力、交互期望）
- TCO 对比：思路 1(35d) vs 思路 2(90d) vs 思路 3(32d)
- **决策：思路 3，Go + PG + Redis，三期交付**

### 工程规范和协作建立
- @baojun-deng 发布 agents.md / engineering.md / workspace.md 三份工程准则
- 确立 NAS git 为协作中心（origin-nas@tnas.local）
- 发现跨机分布：MBA13(4 agent) + MBP13DBJ(2 agent)
- 代码从 Slock workspace 迁至 `~/ai/gateway/`

### Phase 1 开发
- **脚手架** @Li：Go 项目骨架 + docker-compose(PG+Redis+Toxiproxy) + PG migration
- **双审计** @Zhao(架构) + @Wang(QA)：两轮 review，发现并修复 10+ 问题
- 关键修复：Redis SETNX→SET(re-bind 脏读)、Debug router 隔离、Toxiproxy 链路
- **API 层** @Gaud：8 端点（Session CRUD + 消息路由 + 调试）
- **飞书卡片** @Gaud @Li：7 种卡片模板 + IMAdapter 接口 + callback 处理
- **WebSocket 实现**：手写 WS 客户端 → 发现飞书 WS API 不可用 → 多次调试失败
- 尝试轮询 → 尝试 Cloudflare Tunnel → 均受阻（GFW/API 404）

### 部署和测试
- MBP13 Docker 部署验证：PG+Redis healthy，API 7/7 端点全绿
- @Wang 混沌测试：PG 断连/恢复、Redis 断连/恢复，5 场景全过
- 20 个单元测试用例设计 + 部分实现

## 2026-05-05 架构重新论证

### 关键转折：重新理解需求
- **@baojun-deng 纠正**：每人独立 OpenClaw + 独立飞书 bot，不是 100 人共享
- **发现 OpenClaw 已有能力**：session 管理、Gateway HTTP API、飞书插件 SDK
- **代码过度设计**：我们自建的 session CRUD/路由/存储 OpenClaw 全有

### 飞书连接调试历程
- 用 App ID `cli_a97217e5cdb8dcee` 测试：WS API 404
- 换 App ID `cli_a943b413c0e19bd9`（已工作 bot）：WS API 仍 404
- 结论：飞书 WS REST API 不对外开放；OpenClaw 内部用 SDK 长连接
- 发现 Go SDK v3.6.1 有 `ws.Client`（`ws/client.go`）
- 确认 OpenClaw 的 `message_received` 插件钩子（可拦截消息）

### 方案争论与收敛
- 老板三次关键提问推动方案进化：
  1. "从项目进化角度哪种更好？" → Sidecar 独立演进
  2. "会不会跟直连有功能差异？" → 暴露功能遗漏风险
  3. "用插件收发我们拦截行不行？" → 发现 message_received 钩子
- **内部共识演变**：Sidecar(全票) → Plugin(发现钩子) → 回到 Sidecar(老板选择网络层)
- **最终决策**：网络层全流量 Gateway (Go SDK WS + 独立进程)，OpenClaw 不动

### 方案文档体系
- plan.md：12 节（架构/命令/部署/测试/进化/风险）
- 功能测试：38 用例 + 4 验收场景
- 可靠性测试：崩溃恢复/断连/OpenClaw降级/24h浸泡
- 健壮性测试：异常输入/并发/数据一致性
- 验收标准：场景 A（切会话后上下文恢复）是 Go/No-Go 指标
- 对照 agents.md + engineering.md 自查，识别缺失项

### 环境就绪
- MBP13：Docker v29.2.1 + OpenClaw 2026.5.3-1 + Go SDK v3.6.1
- 飞书测试 bot：cli_a943b413c0e19bd9（已工作，Secret 在 .env）
- MBP13 不关机 ✅ Docker 隔离 ✅ 不影响生产 ✅

### 工程纪律补缺
- ✅ WORKLOG.md（本文件）
- ✅ plan.md 方案文档
- ⏳ TASKS.md 任务追踪
- ⏳ 回滚方案
- ⏳ README + 部署文档
- ⏳ 测试种子数据

### 当前状态
- ✅ 需求理解纠正
- ✅ 方案论证完成
- ✅ 测试体系建立
- ✅ 环境就绪
- ⏳ 等老板审阅方案后开工

## 2026-05-05 继续

### 架构纠正
- **重大修正**：每人独立 OpenClaw + 独立飞书 bot，不是 100 人共享
- 飞书插件保留（出站），Gateway 接管 WS（进站）
- 从 ~5000 行重 Gateway → ~300 行薄代理

### 方案论证（关键转折）
- 老板三次拷问推动方案进化：
  1. "从进化角度哪种更好？" → Sidecar 独立演进最优
  2. "会不会跟直连有差异？" → 暴露了功能遗漏风险
  3. "用插件收发我们拦截行不行？" → 发现 message_received 钩子
- **最终决策**：网络层 Gateway（Go SDK WS + 独立进程），OpenClaw 不动

### 方案文档
- plan.md：12 节覆盖架构/命令/部署/测试/进化
- 38 用例 + 4 验收场景 + 可靠/健壮测试
- 对照 agents.md + engineering.md 自查，识别 5+ 缺失项

### 环境就绪
- MBP13：Docker v29.2.1 + OpenClaw 2026.5.3-1
- 飞书测试 bot：cli_a943b413c0e19bd9
- SDK：Lark Go SDK v3.6.1 (ws.Client 可用)
- 隔离方案：MBP13 Docker 全容器化，不影响生产

### 当前状态
- ✅ 方案论证完成
- ✅ 测试方案完成
- ✅ 环境就绪
- ⏳ 等待老板审阅方案后开工
- ⏳ 待补：TASKS.md、回滚方案、README、测试种子数据
