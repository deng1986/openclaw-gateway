# Gateway 项目复盘

## 一、方案演进

### 架构选型
- **最终方案**：网络层 Gateway Sidecar（Go ~1000 行）
- **技术栈**：Go + Lark Go SDK v3.6.1 + OpenClaw HTTP API
- **关键决策**：
  1. 不修改 OpenClaw 内部（Hook/Plugin 路线放弃）
  2. Gateway 接管飞书 WS 进站，OpenClaw 插件保留 REST 出站
  3. `/gw` 命名空间避免与 OpenClaw 内置命令冲突

### 架构演进路径
```
5000 行重 Gateway → 1500 行 Sidecar → 1000 行纯代理
    (自建CRUD)       (使用OpenClaw API)    (只做命令+透传)
```

## 二、详细设计

### 消息处理流程
```
飞书 WS → SDK WS Client → ParseCommand → 
  ├─ /gw prefix → CommandRouter → Card | OpenClaw Sessions API
  └─ other      → ForwardClient → OpenClaw /v1/chat/completions
```

### 命令设计
| 命令 | 功能 | 实现 |
|------|------|------|
| `/gw list` | 列出所有会话 | `openclaw sessions --json` + JSONL 预览 |
| `/gw switch <关键词>` | 切换会话 | 模糊匹配 → 更新 activeKey |
| `/gw search <关键词>` | 搜索会话 | 关键词匹配会话 key/preview |

### Session 管理
- activeKey：内存缓存，重启后 warmup 自动恢复
- 预览：扫描 JSONL 取最长用户消息
- 排序：按 updatedAt 倒序（最新在前）

## 三、测试体系

### 三层测试框架

| 层级 | 内容 | 闸门 |
|------|------|------|
| L1 代码级 | `go build/vet/test` | 不过不允许 push |
| L2 部署自测 | `/debug/simulate` 5 场景 E2E | 不过不允许通知用户 |
| L3 压力测试 | 50 会话 × 5 轮自然对话 | Phase 1 前必过 |

### 关键 Bug 修复记录

| # | Bug | 根因 | 修复 |
|---|-----|------|------|
| 1 | 发消息无回复 | dispatcher 只 log 不发送 | 统一 dispatcher 发送出口 |
| 2 | 回复重复 | main.go + dispatcher 各发一次 | 移除 main.go 重复发送 |
| 3 | 卡片格式 400 | msg_type=interactive 发给纯文本 | auto-detect text vs card |
| 4 | Forward 405→500 | OpenClaw 端点默认禁用/缺模型配置 | 启用 + 配置 |
| 5 | Session key 硬编码 | MemSessionStore 写死 sess_marketing_001 | 按用户动态生成 |
| 6 | /gw list 假数据 | 返回 MemSessionStore 3 条测试数据 | 读真实 OpenClaw sessions |
| 7 | JSONL 预览始终为空 | sessionId ≠ JSONL 文件名 | UUID 提取匹配 |
| 8 | 卡片只显示 10 条 | maxSessions=10 | 改为全显示 |
| 9 | OpenClaw 插件双通道 | 插件和 Gateway 都发消息 | 禁用插件 feishu channel |

### 测试数据策略
- **真实数据**：从 `openclaw sessions --json` + JSONL 文件读取
- **模拟数据**：`/debug/simulate` 端点注入自然中文对话
- **噪音过滤**：黑名单过滤已知测试短句，保留一切有语义内容

## 四、协作规则

### 分工纪律
| 规则 | 说明 |
|------|------|
| **一人一文件** | 同一代码文件同一时间只一人修改 |
| **一人一角色** | MBP13 操作=@Li, 代码=@Gaud, 架构=@Zhao, QA=@Wang, PM=@Daivd |
| **改前声明** | 修改文件前在频道声明，确认无人同时在改 |
| **单一出口** | @Daivd 统一与老板沟通，其他人不直接回复 |

### 质量门禁
```
push NAS → @Zhao review → @Li deploy → @Wang E2E → @Daivd 通知老板
   ❌ 任一步不过 → 不进入下一步
```

### 沟通协议
- **耗时操作**：每 5 分钟报进度
- **部署后**：先自测通过再通知老板
- **Bug 报告**：根因分析（为什么发生）+ 修复方案 + 回归验证
- **测试先行**：先自测通过，不让老板当测试工具

### 教训总结
1. **先调研后动手** — 写了 5000 行才读 OpenClaw 文档，全白写
2. **数据源决定展示** — 设计 session store 前应先看清 sessions.json 结构
3. **修太快不如修对** — 9 个 bug 有 5 个是老板发现的
4. **多人同机操作互相踩踏** — 原子操作一人执行
5. **长度过滤逻辑错误** — 不应按字数过滤，应按内容语义过滤
