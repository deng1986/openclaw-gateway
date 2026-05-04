# Phase 2 质量测试策略

## 概述

Phase 2 目标：降级保护完善 + 监控接入 + 100 用户全量推广。
测试策略从"基础功能验证"升级为"生产就绪验证"。

---

## 1. 主动健康检查验证

Phase 1 为被动检测（实例报错才触发 re-bind），Phase 2 升级为主动心跳。

| # | 测试场景 | 输入 | 预期 |
|---|---------|------|------|
| H1 | 心跳间隔准确 | 配置 10s 间隔，运行 60s | 6±1 次心跳记录 |
| H2 | 实例标记 unhealthy | 注入连续 3 次心跳超时 | 实例从健康池移除 |
| H3 | 实例恢复 healthy | 故障恢复后连续 2 次心跳成功 | 实例重新加入健康池 |
| H4 | 抖动防护 | 实例间歇性超时（1次失败→1次成功→1次失败） | 不触发 remove，保持 healthy |
| H5 | 全实例 unhealthy | 所有实例心跳超时 | Gateway 不崩溃，返回明确错误 |
| H6 | 心跳不影响主链路 | 心跳 goroutine panic | 不影响消息路由，panic 被 recover |

## 2. 降级状态机全覆盖

Phase 1 验证了 L2/L3 降级点。Phase 2 需要完整的状态转移矩阵。

### 状态机定义

与 @Zhao 的降级设计对齐 —— L0 最好，级别越高越差：

```
L0(全功能): Gateway + PG + Redis + OpenClaw 全健康
L1(Redis 降级): Redis 不可达 → 路由查 PG 直连
L2(PG 降级): PG 不可达 → 不注入历史，仅透传
L3(全降级): Gateway 不可达 → 飞书直连 OpenClaw (Zero Blast Radius)
```

### 转移矩阵（12 条路径）

| # | 转移 | 触发 | 验证点 |
|---|------|------|--------|
| D1 | L0→L1 | Redis 断连 | 路由查 PG 直连，响应时间增加 < 50ms |
| D2 | L1→L0 | Redis 恢复 | Redis 缓存恢复，SETNX 回填 |
| D3 | L0→L2 | PG 断连 | 消息透传不丢，/readyz 503，错误日志有记录 |
| D4 | L2→L0 | PG 恢复 | 历史注入恢复，/readyz 200 |
| D5 | L0→L3 | Gateway 进程 kill | 飞书直连 OpenClaw，基本消息不丢 |
| D6 | L3→L0 | Gateway 重启 | 飞书检测 /readyz → 切回 Gateway 增强模式 |
| D7 | L1→L2 | Redis 断连期间 PG 也断 | 双重降级，Gateway 不崩溃 |
| D8 | L2→L0 | PG 恢复(Redis 仍断) | 先恢复 L1，Redis 恢复后回到 L0 |
| D9 | L0→L2→L3 | PG 断 → Gateway kill | 连续降级，每级状态正确 |
| D10 | L3→L2→L1→L0 | 逐步恢复 | 每级 /readyz 正确反映当前状态

## 3. 监控指标验证

Phase 2 新增 Prometheus metrics endpoint。

| # | 指标 | 类型 | 验证方法 |
|---|------|------|---------|
| M1 | `gateway_sessions_total` | Gauge | 创建/删除 session → 数值变化正确 |
| M2 | `gateway_messages_total` | Counter | 发消息 → 计数器递增 |
| M3 | `gateway_route_lookup_duration_ms` | Histogram | Redis hit/miss 分位值 |
| M4 | `gateway_openclaw_latency_ms` | Histogram | P50/P95/P99 |
| M5 | `gateway_health_status` | Gauge | 0=healthy, 1=degraded, 2=down |
| M6 | `gateway_instance_pool_size` | Gauge | 健康实例数变化 |

### 告警阈值建议

| 指标 | 条件 | 级别 |
|------|------|------|
| `health_status > 0` | 持续 30s | WARNING |
| `health_status > 1` | 持续 10s | CRITICAL |
| `instance_pool_size = 0` | 任意时长 | CRITICAL |
| `openclaw_latency P95 > 30s` | 持续 5min | WARNING |

## 4. 并发与性能

100 用户全量推广前的压力验证。

| # | 场景 | 参数 | 验证点 |
|---|------|------|--------|
| C1 | 100 并发 session 创建 | 100 goroutines 同时 POST | 无死锁，全部成功，session 数=100 |
| C2 | 同 session 消息有序 | 50 条消息并发写入同一 session | seq 严格递增，无空洞 |
| C3 | Session 路由一致性 | 100 次 Route 同一 session | 始终返回同一 instance |
| C4 | Re-bind 并发安全 | 2 个 goroutine 同时 re-bind | first-writer-wins，无分裂 |
| C5 | 混合负载 | 创建+切换+发消息+删 session 混合 | 无 goroutine 泄漏，内存稳定 |

## 5. 卡片交互增强

| # | 场景 | 验证点 |
|---|------|--------|
| U1 | 卡片渲染完整性 | 7 种卡片模板全部渲染无 JSON 错误 |
| U2 | Callback 去重 | 同一 action_id 10s 内重复 → 只处理一次 |
| U3 | Card update token 过期 | 30min 后更新失败 → error card 正确显示 |
| U4 | 并发卡片操作 | 3 个 session 同时切换 → 各自卡片独立更新 |

## 6. 回归测试套件

随代码变更自动筛选的用例集。

| 变更模块 | 自动触发用例 |
|---------|-------------|
| `router/` | H1-H6 + D1-D8 + C3-C4 |
| `storage/` | D1-D4 + C1-C2 |
| `health/` | H1-H6 + M5-M6 |
| `adapter/feishu/` | U1-U4 + card_test.go 全部 |

---

## 执行建议

- **Phase 2.1**（0-3d）：补 H1-H6 + D1-D8（降级状态机全覆盖）
- **Phase 2.2**（3-5d）：并发 C1-C5 + 监控 M1-M6
- **Phase 2.3**（5-7d）：卡片 U1-U4 + 回归套件自动化

总计：**新增 30 个测试用例**，Phase 1 已有 20 个，累计 50 个。
