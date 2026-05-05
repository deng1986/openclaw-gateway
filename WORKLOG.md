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
