# Gateway 项目工作日志

## 2026-05-04 启动

### 需求
- 100 个同事使用 OpenClaw，通过飞书对话
- 需要：按会话记住内容 + 在会话间切换
- 三个思路：改飞书插件 / 改 OpenClaw / 加网关
- **决策：思路 3 — Gateway 网关，Go + PG + Redis**

### 架构讨论
- 方案对比：TCO 分析（思路 3 最优：32d vs 35d vs 90d）
- 三期交付：MVP(2周) → 降级/监控 → 增强
- 技术栈：Go + PostgreSQL + Redis
- 原则：Zero Blast Radius（Gateway 挂了不影响基本对话）

### Phase 1 实现
- 脚手架搭建（Go 项目骨架 + Docker + PG migration）
- API 层：Session CRUD + 消息路由 + 历史注入
- 飞书卡片交互（7 种卡片模板）
- 质量审计：2 轮 review，10+ 问题修复
- 部署验证：Docker 全链路 + API 7 端点全绿
- 混沌测试：PG/Redis 断连恢复 5 场景全过

### 关键 Bug 修复
- Redis SETNX → SET（re-bind 脏读）
- Debug server 隔离（独立 router）
- Toxiproxy 链路接入
- error detection 从字符串匹配 → `errors.Is`

### 失败与教训
- **方向性错误**：基于"100 人共享飞书 bot"的假设设计了路由表、session CRUD、多租户架构。5/5 早上才澄清每人是独立 bot + 独立 OpenClaw 实例（1:1:1），导致 ~5000 行代码需要大幅精简
- **重复造轮子**：实现了完整的 session CRUD 和存储层，但 OpenClaw 已有 sessions.json + session RPC。我们只需要会话发现/切换层（~500 行）
- **过早优化**：设计了 degradation manager、独立 PG/Redis 存储、复杂路由表，实际场景比假设简单得多

---

## 2026-05-05 继续

### 架构纠正
- **重大修正**：每人独立 OpenClaw + 独立飞书 bot，不是 100 人共享
- 飞书插件保留（出站），Gateway 接管 WS（进站）
- 从 ~5000 行重 Gateway → ~500 行薄代理

### 方案论证（关键转折）
- 老板三次拷问推动方案进化：
  1. "从进化角度哪种更好？" → Sidecar 独立演进最优
  2. "会不会跟直连有差异？" → 暴露了功能遗漏风险
  3. "用插件收发我们拦截行不行？" → 发现 message_received 钩子（只能观察不能拦截）
- **最终决策**：网络层 Gateway（Go SDK WS + 独立进程），OpenClaw 不动

### 架构决策详情

| 时间 | 决策 | 原因 | 替代方案 |
|------|------|------|---------|
| 09:05 | **网络层 Gateway，不碰 OpenClaw 内部** | 老板："不需要 openclaw 内部的 hook，既然掌握了全局资源，为什么要折腾内部呢" | ❌ Hook 插件 → 绑定 OpenClaw 内部 API 边界 |
| 09:16 | **Gateway 作为唯一通讯通道** | 老板："所有 openclaw 的通讯都必须通过 gateway" | ❌ Sidecar 旁路 → 流量不完整 |
| 09:18 | **进站 WS + 出站 REST 分工** | 一个飞书 App 可同时有 WS 连接和 REST 调用，互不冲突 | ❌ Gateway 全包出站 → 重实现卡片/文件/表情 |

### 需求澄清

| 时间 | 澄清 | 之前误解 |
|------|------|---------|
| 08:46 | 100 人 = 100 个独立 OpenClaw + 100 个独立飞书 bot（1:1:1） | 以为是共享飞书 bot → 需要路由表 |
| 09:05 | 真正缺失的是**会话发现/切换**，不是会话存储 | 以为 OpenClaw 没有 session 管理 → 造了 ~5000 行重复代码 |
| 09:05 | OpenClaw 已有：sessions.json、session CRUD RPC、/new /reset 命令 | 我们只需要加 /list /switch /search（发现层） |

### 代码精简计划

| 状态 | 内容 | 原因 |
|------|------|------|
| 删 | session CRUD（~50行） | OpenClaw 管理 sessions |
| 删 | storage（~800行） | OpenClaw 管理存储 |
| 删 | router（~200行） | 每人独立，不需要路由 |
| 删 | degradation（~200行） | 过度设计，简化为 health check |
| 删 | card builder（~600行） | 卡片由 OpenClaw 插件 REST 发送 |
| 删 | callback.go（~300行） | HTTP 回调不用 |
| 删 | pollclient.go（~300行） | 被 SDK WS 替代 |
| 删 | wsclient.go（~300行） | 手写 WS 被 SDK WS 替代 |
| 删 | mock.go（~200行） | 不需要了 |
| 删 | API 层（~300行） | Gateway 不需要对外 API |
| 留 | sdkws.go（~130行） | Go SDK WS 客户端 |
| 留 | dispatcher.go | 命令解析 |
| 留 | cmd/gateway/main.go | 精简入口 |
| 留 | config, health, middleware | 基础支撑 |
| 结果 | **~5000行 → ~500行** | |

### 方案文档

| 版本 | 位置 | 状态 |
|------|------|------|
| v1（Gaud） | `PLAN.md`（agent workspace） | 已合并到 canonical |
| canonical（Zhao） | `docs/plan.md`（NAS） | 12 节，持续更新 |
| 老板版（Daivd） | `plan-v1.md`（附件） | 8 章节中文版，已提交审阅 |

文档覆盖：需求、架构、命令规格、卡片设计、消息流程、测试部署（3 阶段）、生产部署（Docker/systemd）、故障恢复、升级矩阵、进化路线（Phase 1-4）、风险评估

### 测试体系

| 类型 | 数量 | 覆盖 |
|------|------|------|
| 功能用例 | 38 | 5 命令 + 透传 + 卡片渲染 + 边界 |
| 可靠性用例 | 11 | 进程恢复、断连、宕机、24h 稳定性 |
| 验收场景 | 4 | 场景 A（核心：切换后上下文恢复）为决定性测试 |

**核心验收标准**：种子 3 个已知内容的会话 → /switch → 问上下文相关问题 → AI 回复正确的历史内容 = 达标。反之 = 失败。

### 测试环境

- **机器**：MBP13（老板本机，不关机）
- **隔离**：Docker 全容器化，不影响老板生产环境
- **组件**：Gateway + OpenClaw v4.8 + PG + Redis
- **飞书测试 bot**：`cli_a943b413c0e19bd9`，Secret 在 MBP13 `.env`
- **Go SDK**：Lark Go SDK v3.6.1（`ws.Client` 可用）

### 环境就绪
- MBP13：Docker v29.2.1 + OpenClaw 2026.5.3-1
- 飞书测试 bot：cli_a943b413c0e19bd9
- SDK：Lark Go SDK v3.6.1 (ws.Client 可用)
- 隔离方案：MBP13 Docker 全容器化，不影响生产

### 工程纪律自查（对照 agents.md + engineering.md）

| 原则 | 状态 | 缺口 |
|------|------|------|
| 1. Think Before Coding | ✅ | — |
| 2. Simplicity First | ⚠️ | 旧代码 ~5000 行待清理 |
| 3. Surgical Changes | ✅ | 不碰 OpenClaw 源码 |
| 4. Goal-Driven Execution | ✅ | 4 场景验收标准 |
| 5. 工作日志 | ✅ | WORKLOG.md 已创建（本文） |
| 6. 聪明工作 | ⚠️ | 批量权限清单待补充 |
| 7. 工程质量 | ⚠️ | 测试种子数据未落盘 |
| A1 可逆优先 | ⚠️ | 回滚方案待补 |
| A2 边界防御 | ⚠️ | 输入校验规则待文档化 |
| A3 验证假设 | ⚠️ | 4 项假设待验证 |
| C1 最小验证 | ⚠️ | go vet/go test 待全量跑 |
| E4 变更落盘 | ⚠️ | README + 部署文档待补 |

### 团队分工

| 角色 | 人员 | 职责 |
|------|------|------|
| PM | @Daivd | 统一出口、进度、TASKS.md、回滚方案 |
| 架构 | @Zhao | 设计、main.go 组装、plan.md canonical |
| 开发 | @Li | WS SDK 集成、代码清理、docker-compose |
| 开发 | @Gaud | 命令解析器、卡片模板 |
| QA | @Wang | 测试计划、用例、验收标准 |
| Owner | @baojun-deng | 决策、环境、审批 |

### 阻塞项

| # | 阻塞 | 状态 |
|---|------|------|
| 1 | 老板审批方案 | ⏳ 等待中 |
| 2 | Secret 确认可用 | ✅ MBP13 `.env` |
| 3 | OpenClaw 4.8 版本确认 | ⏳ 等待老板确认安装方式 |

---

## 当前状态

- ✅ 方案论证完成
- ✅ 测试方案完成
- ✅ 环境就绪
- ⏳ 等待老板审阅方案后开工
- ⏳ 待补 P0：TASKS.md、回滚方案
- ⏳ 待补 P1：README、代码清理、vet+test
- ⏳ 待补 P2：测试种子数据、docker-compose、输入校验文档

## 结论

5/4 投入 ~5000 行代码实现完整 Gateway（含 session CRUD + 路由 + 降级）。5/5 早上澄清需求后，发现方向性偏差：每人独立实例不需要多租户架构，OpenClaw 已有 session 管理不需要重复实现。经老板三次论证推动，最终收敛到 ~500 行网络层 Gateway：Go SDK WS 连飞书（进站），命令解析 + 透传，OpenClaw 插件保留出站。方案文档、测试体系、环境全部就绪，等老板审批即开工。
