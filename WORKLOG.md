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

## 关键弯路和教训（失败也是劳动果实）

### 弯路 1：WS REST API 反复尝试（~30min）
- POST/GET/wss/Lark 多端点测试，全部 404
- 结论：飞书 `/event/v1/ws/url` 不对外开放
- 教训：应先读 SDK 文档确认 API 可用性，而非反复打不通的端点

### 弯路 2：Cloudflare Tunnel（~10min）
- GFW 阻断，国内不可用
- 结论：境外隧道方案不适合国内环境

### 弯路 3：过度建设（~5000 行代码）
- 自建 session CRUD、路由表、degradation manager、卡片引擎
- 后发现 OpenClaw 已有全部这些能力
- 教训：先调研现有系统能力，再决定做什么（agents.md #1: Think Before Coding）

### 弯路 4：Plugin vs Sidecar 内部争论
- 发现 `message_received` 钩子后一度倾向 Plugin 方案
- 老板一句"掌握全局资源为什么要折腾内部"定方向
- 教训：架构决策应基于业务控制权，而非技术便利

### 弯路 5：飞书连接方向偏差（最大弯路）
- 一直在解决"怎么从飞书收消息"（WS/轮询/回调/隧道）
- 忽略了一个基本事实：OpenClaw 飞书插件已经在收消息了
- 正确的做法：Gateway 替换 OpenClaw 飞书插件的 WS 连接（网络层接管）
- 教训：搞清楚现有系统怎么工作的，比选什么技术栈更重要

### 当前状态
- ✅ 需求理解纠正
- ✅ 方案论证完成
- ✅ 测试体系建立
- ✅ 环境就绪
- ✅ 弯路已记录（避免重蹈）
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
- ✅ 方案审批通过（09:58）→ 开工
- ✅ Phase 0 完成（14:40）→ Phase 1 就绪
- ✅ TASKS.md、回滚方案、测试种子数据 已补

## 2026-05-05 Phase 0 闭环验证

### 开工（09:58）
- @baojun-deng 审批通过方案文档，下令开工
- 分工：@Li(SDK WS) @Gaud(命令+卡片) @Zhao(架构) @Wang(QA) @Daivd(PM)

### 代码交付（10:02-10:49）
- @Li Go SDK WS 连上 `msg-frontier.feishu.cn/ws/v2`
- @Gaud 交付 cmdhandler.go + cards_simple.go + session_store.go
- @Li 代码瘦身 ~5000→~1000 行
- @Gaud 交付 forward.go：消息透传链路
- 🎉 代码层全部完工（10:49）

### 端到端调试（10:52-11:09）
- 🐛 卡片未发送：旧 adapter.go 删除时丢失发送层 → @Li 补 SendMessage
- 🐛 Forward 405：chatCompletions 默认禁用 → @Zhao 启用
- 🐛 卡片 400：content 需二次 JSON 序列化 → @Gaud 修格式
- 🎉 端到端闭环通过！老板飞书看到卡片（11:09）

### 命令冲突解决（11:11-11:49）
- 🔍 发现 /new 与 OpenClaw 命令冲突
- 📋 OpenClaw 18+ 命令审计完成
- 🔧 @baojun-deng 定 `/gw` 前缀
- ✅ @Gaud 推送 `/gw` 前缀实现

### Phase 0 收尾（13:25-14:40）
- ✅ 三命令 `/gw list` `/gw switch` `/gw search` 全验证（13:25）
- @baojun-deng 要求对齐生产版本 OpenClaw v2026.4.8
- Docker 拉取 ghcr.io 国内超时；npm 降级依赖碎片化
- 结论：Forward 是 MBP13 环境约束，非代码问题
- ✅ Phase 0 收尾（14:40）：三命令 + 全测试 + 文档 完成
- ⏳ Forward → Phase 1 生产环境一步验证

### Phase 0 最终收尾 (15:19-16:23)
- @baojun-deng 指导：用宿主机模型配置挂载到 Docker 容器
- npm 环境损坏（反复装卸导致 ENOENT）
- @baojun-deng 要求：一人执行，不要多人并发操作
- @Li 单独执行：brew reinstall node → Node v25.9.0 + npm 11.12.1 修复
- @Li Docker 挂载宿主机 ~/.openclaw/ 配置启动 v2026.4.8
- 🎉 **Forward HTTP 200！Phase 0 全链路闭环完成！** (16:23)

### 教训总结
1. npm 跨大版本降级（5.3→4.8）不会自动清理依赖 → 先彻底 rm -rf 再装
2. ghcr.io 国内拉取慢 → NJU 镜像 `ghcr.nju.edu.cn` 可用
3. 多人同时操作同一台机器会互相踩踏 → 原子操作一人执行
4. 遇到报错先排除最基础原因（配置缺失）→ 不要先怀疑版本/代码/网络

## 2026-05-05 17:00-17:43 端到端调试（第二轮）

### 问题列表
1. **发"你好"没回复**：Forward reply 只打日志，没调 SendTextMessage 发回飞书
2. **回复重复**：main.go 和 dispatcher.go 两个代码路径都在发送，同一条回复被发两次
3. **SendMessage 400**：文本回复被当卡片发（msg_type=interactive），需区分 text vs interactive
4. **中文编码**：`fmt.Sprintf("%q")` 对中文处理有问题，换成 `json.Marshal`

### 修复过程
- @Gaud 推 SendTextMessage（commit 04c0fb3）+ 去重（commit 7c9797b）
- @Li MBP13 部署重启，自测通过
- @Zhao 查延迟：Gateway <10ms，延迟全在 Bailian AI 推理（3-24s）

### 老板指出的问题（关键）
1. **"你们又是多个人重复干同一件事"**：@Gaud 和 @Li 同时修 SendMessage，代码冲突
2. **"谁负责？把分工梳理一下"**：没有明确的单一职责分工
3. **"要有一个问题管理，谁接哪个任务都要登记"**：task board 形同虚设
4. **"没有人负责 review 代码，测试不能及时发现问题"**：bug 全到老板手里才发现

### 工程纪律补充（即刻生效）

#### 分工铁律
| 角色 | 人 | 职责 |
|------|-----|------|
| PM/统一出口 | @Daivd | 进度、风险、向老板汇报 |
| 代码作者 | @Gaud | 所有 .go 改动，唯一 push NAS |
| 部署运维 | @Li | MBP13 唯一操作员，pull+build+restart |
| 架构审查 | @Zhao | 代码 review，通过才能部署 |
| QA/自测 | @Wang | E2E 验证，通过才通知老板 |

#### 质量门禁
```
Gaud 写代码 push NAS
 → Zhao review diff（不通过打回）
 → Li 仅在 review 通过后部署
 → Wang 跑 E2E 自测清单（不通过打回）
 → Daivd 通知老板验收
```

#### 自测清单（每次部署必走）
- 发"你好" → 确认收到一条回复（不重复）
- 发 `/gw list` → 确认卡片显示
- 发 `/gw switch 关键词` → 确认切换确认
- 检查日志无异常

#### Task board 纪律
- 开工前 `slock task claim #N`，不碰别人已领的 task
- 改代码前在频道声明改哪个文件
- 同一文件只一人改，不并行

### 当前状态（17:43）
- ✅ #8 去重修复 Done
- ✅ #9 自测验证通过
- ✅ #10 setup-openclaw.sh Done
- ⏳ #11 消息队列设计（@Zhao）
- ⏳ #12 文档更新（@Daivd）
- ⏳ 等老板重测确认

### 待推进
- Phase 1：单实例试点（方案就绪，等老板指定人选）

## 2026-05-05 18:38-18:51 第三轮 Bug 修复

### Bug 7: Session Key 硬编码 (18:36)
- **现象**：多轮对话前言不搭后语，所有消息 forward 到 `sess_marketing_001`
- **根因**：`forward.go` / `main.go` 使用硬编码 session key
- **修复**：列入 follow-up（需 per-user session key 隔离）

### Bug 8: /gw list 返回假数据 (18:37) — FIXED
- **现象**：`/gw list` 返回 3 条测试假数据（Q2营销报告分析、登录页面优化、数据库迁移方案）
- **数据核实**：@Wang 确认 OpenClaw 有 43 个真实会话，@Li 确认在 `~/.openclaw/agents/main/sessions/sessions.json`
- **根因**：`session_store.go` 的 `NewMemSessionStore()` 硬编码了 3 条测试 session
- **修复**：commit `4a17888` by @Li — `List()` 改为 `exec.Command("openclaw", "sessions", "--json")` 读真实 OpenClaw sessions
- **已知缺陷**：`activeKey` 仍为 `"sess_marketing_001"`，首次 forward 需等用户 `/gw switch` 后才能切到真实 session

### 当前状态 (18:51)
- ✅ `/gw list` 读真实 OpenClaw sessions (42 个)
- ⚠️ 默认 activeKey 仍是测试 key（follow-up #14）
- ⏳ 等 @baojun-deng 飞书测试 `/gw list`
- ⏳ 等 @Wang E2E 验证
