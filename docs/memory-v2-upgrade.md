# Memory V2 升级与 Prompt V2

本版本只运行 `internal/memory`。Postgres 保存事实、来源、策略、形成任务和索引 outbox；Redis 是可丢失的 V2 工作窗口；RAG 是可重建索引。`chat_records` 是审计证据，Session 保存区域元数据与用量，两者不等于 Agent 记忆。

## 升级步骤

1. 备份 Postgres，并停止旧版本进程，避免迁移期间旧进程继续写入归档表。
2. 使用新二进制和相同的数据库环境变量（`DB_HOST/DB_PORT/DB_USER/DB_PASSWORD/DB_NAME`）或 `--dev-config` 预览迁移。该模式只连接 Postgres，不启动 Redis、Adapter、Agent 或 HTTP 服务。

   ```bash
   ./juan-niang-neo --dev-config dev.yaml --migrate-memory-v2 --dry-run
   ./juan-niang-neo --dev-config dev.yaml --migrate-memory-v2
   ```

3. 检查输出 JSON 的 `run.status/added/reused/skipped/failed` 与 `results`。预览不建表、不取得写锁、不保存报告；正式迁移保存报告，并在失败时以非零状态退出。失败来源可修复后重跑；已提交批次不会重复导入。
4. 正常启动新版本。在「Agent 记忆 → 索引维护 → 迁移状态」确认最近迁移、形成队列与索引队列；按区域策略启停。

CLI 使用 Postgres 会话级互斥锁、每条来源的唯一键和分批读取/事务。旧表不更新、不删除、不再自动建表。新版本不提供 V1 双写、shadow、放量开关或 V1 API。回退必须停止新进程并恢复兼容的程序及备份；不能仅切换环境变量。

## 数据与配置转换

| 来源 | 转换 | 优先级与校验 |
|---|---|---|
| `short_term_memories.window_size` | 区域 `working_window` | 现有 V2 策略优先；有效范围 1–1000，无效值改用 100 |
| V1 `auto_compact` | 迁移元数据保存原值 | 不沿用旧启停；新区域继承 V2 默认形成策略 |
| `long_term_memories` 热区/TTL/GC | 归档到迁移记录 | 使用 V2 自身衰减与形成参数 |
| `long_term_memory_items` | 原 ChatArea 的 `legacy_summary` | 来源时间与内容哈希；同事务创建索引 outbox |
| `skill_memories` | 未激活的 `learned_style` | 必须人工审核，不自动共享群内黑话 |
| Memory `layer=core` | Prompt `type=personality` | 按来源与内容去重；保留原启用状态 |

来源去重键保存在 `memory_migration_records`，运行摘要在 `memory_migration_runs`。兼容此前 `legacy-memory:<id>` 和技能来源标识。已导入、已撤销、已禁用或软删除的目标不会被重复运行重新激活。无归属、敏感或超限内容留在旧归档中，报告说明跳过原因。V1 缓存不直接迁移。

空的 V2 工作窗口按需从同区域、未撤销、仍在 TTL 内的普通用户/Agent 原文恢复；旧插件输出不反推接收策略。清除区域记忆会写入恢复边界，Redis 丢失也不会重新恢复清除前的原文。实时接收和恢复使用相同的幂等标识。

## 运行边界与学习

所有主 Agent、相关性与违禁判断、最近消息工具、手动 Compact 和自动形成均使用 V2。初始化失败报告启动错误。Compact 是 V2 形成任务：学习有来源的事实、关系与群文化，更新工作摘要；不再写全局 V1 技能文本。每个 ChatArea 独立串行形成，不同区域可并行。

群/私聊按 ChatArea UUID 隔离，即使目标 QQ 号相同也不会互相召回；当前批次参与成员之外的个人画像不进入候选集。插件输出策略任一层 `none` 均阻断，自动长期提取须各层共同允许。审计仍可保存允许展示的脱敏正文，不能用审计恢复接口绕过插件 `memory=none`。

区域禁用时不观察、不形成、不召回该区域工作窗口、摘要或长期事实；已激活的全局表达风格/自传仍仅供主 Agent 使用。普通召回不强化记忆；独立的新证据才强化，pin 才停止衰减。

近期对话统一从 V2 工作窗口注入，主 Agent 不再独立拉取 OneBot 历史补充提示词，避免已撤销原文、敏感内容和 `memory=none` 输出重新进入上下文。重启后仍按上述证据恢复规则恢复窗口。

插件自动提取会在证据链记录每个来源的 PPID 和 execution ID；来源唯一时同步投影到条目。相关性和违禁分类器还会检查完整证据链，兼容旧版缺少条目归属的记忆；管理面的插件筛选同样覆盖多来源和旧来源。插件事实槽位按 ChatArea、成员、插件 PPID 与 fact_key 隔离。正常启动会增量新增来源 PPID 字段，并先建立包含 PPID 的事实唯一索引，再移除旧索引；不会恢复之前已被取代的事实。

衰减 GC 使用稳定 ID 游标分批遍历，固定记忆不会阻塞后面的条目，显式 TTL 过期也会继续处理后续批次。管理员新增状态记忆必须指定未来 180 天内的到期时间，控制台以分钟输入有效期，Mock 执行相同校验。

## 联调后的形成与上下文规则（2026-12-25）

- 形成时提供最多 40 个当前区域、参与成员的现有槽位（包括有效值），不读取其他成员画像、外区数据或插件来源条目。提示词要求复用已有槽位。服务层只对有限已知别名（如 `regular_meeting_time/recurring_meeting_time → meeting_time`）与逐字内容的空格、引号、句末标点差异作归一，不以向量相似度覆盖事实，也不抹掉小数点和时间冒号。
- 只有形成管线使用别名规则；插件显式记忆的业务键不变。下一条可信形成写入同一槽位时，在事务内将旧别名的活跃版本收敛为一个新版本，保留旧行、证据和索引删除 outbox，不批量修改历史条目。Postgres 区域事务锁与唯一约束防止多个形成写入产生并行活跃版本。
- 纯旁听群文化必须有精确 `source_refs`，至少来自两名成员的两条独立消息，或同一成员的三条独立消息。assistant 复述、同一平台消息重放不算支持。单条玩笑保留在工作上下文，不形成长期条目；用户画像只允许当前成员自身直接交互的证据。跨形成批次最多携带工作窗口中 20 条已覆盖旁听作支持，只有新消息才触发下一轮。
- 对已归档、进入本轮 Agent 的长期回复反馈，确定性提取有限策略（长短、结构、例子和澄清）。一条“以后先说结论，再给步骤，附最小例子”可形成结构和示例两个独立槽位；引述、条件句、临时要求与否定的正向规则不强行学习。应答策略仍有真实来源，遵守成员、区域隔离与撤销；旧激活策略文案兼容。
- 应答反馈从形成输入及工作摘要中剔除，原文、当前请求和工作窗口保持原样；混合消息中的称呼、群事实仍保留。只有反馈、assistant 回声或被插件消费的命令时，避免不必要的形成模型调用，同时推进覆盖游标。
- 当前批次已在模型输入中的消息，按平台消息 ID 在召回预算计算前排除其工作窗口副本，为更早的有用历史留出预算；同号插件结果不受影响。模型与 Token 预算没有修改。
- 记忆列表返回 `status`（数据库生命周期）和 `effective_status`（按请求时刻计算的有效状态）。TTL 已到、GC 尚未运行时，界面立即显示“已过期”，状态筛选及分页总数也按有效状态计算。到期项不能通过固定或纠正绕过 TTL，须新建带有效期的记忆。

这些措施是确定性边界与提示词优化，不保证任意自然语言的语义去重或所有复杂反馈都能识别；无法确认时保留在近期上下文，管理员可查看来源并纠正。未增加模型、reranker 或 sidecar。

## Prompt V2

`/prompts` 有两个一级标签：

- 人格提示词：核心人格、表达风格、自传记忆。
- 其他提示词：System、Custom，支持类型筛选。

核心人格使用现有 Prompt CRUD、`type=personality`；不再通过 Memory 人格召回重复注入。静态编译顺序为锁定内核 → System → 人格 Prompt → Custom，编译预览显示版本、hash、长度与内容。Prompt 变更使编译缓存立即失效。

技能只附加匹配技能名称；其引用的启用 Prompt 已包含在静态编译中，不重复注入，也不会重新启用停用项。缓存通过代次检查防止并发旧编译覆盖失效操作。旧库非锁定 System 在「其他提示词」中显示为「System（历史）」，可启停、删除，编辑保存后转为 Custom；在编辑前保留原编译顺序和启用状态。

表达风格与自传保存在 V2 的 `agent_persona_items`，仅支持 `learned_style/autobiographical`。候选不进入上下文，管理员激活后才生效。三类均使用表格与新增/详情编辑弹窗，支持启停和确认后软删除。System 保持内核锁定权限。

## 管理接口

所有路径以下表 `/api/v1` 为前缀，需要管理员认证。

| 方法 | 路径 | 语义 |
|---|---|---|
| GET/POST | `/memory-v2/persona` | 列表/创建表达风格、自传候选 |
| GET/PUT/DELETE | `/memory-v2/persona/:id` | 详情/修改/软删除；核心人格不接受 |
| PUT | `/memory-v2/persona/:id/toggle` | `{is_active}` 激活/停用 |
| GET | `/memory-v2/plugin-policies/catalog` | 已安装、停用及卸载后留存策略；返回 manifest、override、current 与策略来源 |
| PUT | `/memory-v2/plugin-policies/:ppid` | 保存覆盖，不得突破 manifest 或区域策略限制 |
| GET | `/chat-areas/:id/evidence` | 全部新旧原文的分页脱敏投影 |
| GET | `/chat-areas/:id/evidence/:recordID` | 同时校验区域和记录 ID 的详情 |
| POST | `/chat-areas/:id/evidence/:recordID/forget` | 撤销原文，级联派生记忆、摘要及审计投影 |
| GET | `/memory-v2/status` | 最近 CLI 运行、导入数量、形成及索引队列 |

证据列表支持 `source=user/agent/plugin/groupmgr/legacy`、`status=visible/revoked`、RFC3339 `from/through`（左闭右开）、`limit=1..100` 和非负 `offset`。正文与工具摘要先脱敏再限长；敏感内容仅元数据，已撤销记录正文屏蔽。证据不是仅从 memory_sources 反查的子集，也不受历史归档切换点截断。

旧 `/memory/:chatAreaID/short-term`、`/long-term`、`/memory/sync-rag*` API 已移除。前端旧 `/memory` 入口重定向至 `/memory-v2`。

## 控制台与 Mock

「Agent 记忆」保留区域记忆、插件记忆、索引维护两级标签。条目分开显示类型/状态；区域维护提供重建索引、清除区域记忆及证据表。「关于」替代系统设置，修改密码从账户菜单或关于页独立弹窗进入，成功后退出登录。

```bash
cd web
npm ci
npm run mock -- --host 127.0.0.1 --port 5189 --strictPort
```

演示账号 `admin` / `Admin123`。Mock 数据只在开发服务器内存中，重启恢复；密码可在本次演示中修改。`POST /api/v1/mock/reset` 恢复种子，`POST /api/v1/mock/scenario` 设置一次失败，例如 `{"fail_next":"PUT /memory-v2/plugin-policies/:ppid"}`。这些端点仅在 `VITE_MOCK=true` 的开发中间件存在，正式 Go 服务没有。

样例覆盖同号群聊/私聊、待审核风格、已卸载插件策略、旧原文、撤销记录及敏感元数据。复验建议依次检查 Prompt 新增/编辑/启停/删除、插件策略失败保留输入、证据越区与撤销、清除后恢复边界、密码失败与成功退出，以及 1440/1024/390 下深浅主题。

## 本次验收记录

- Go 构建、`go vet ./...`、全量 `go test -race ./...` 通过；移除 Session 旧 Redis 历史依赖后，另跑 Agent 相关竞态测试通过。
- 使用本机已有 `postgres:16-alpine`、`redis:7-alpine`，在隔离临时数据库运行迁移、互斥锁、来源事务回滚续跑、既有 V2 策略优先、证据撤销和 Redis 并发重放测试。真实 CLI 预览未创建任何目标表，正式迁移新增 4、跳过 1，重复执行新增 0。
- 真实 HTTP 联调验证 V1 路由 404、人格单次注入和缓存失效、人格 CRUD、插件策略目录、证据脱敏/越区拒绝/撤销；正常启动没有补建缺失的 V1 表，并正常优雅退出。
- 前端类型检查、生产构建及 Docs 生产构建通过。Vite 仍提示现有部分页面分包超过 500 kB；Docs LLM 导出插件仍提示部分历史页面摘要过长。这些为构建警告。
- 无头 Chromium 验证 1440/1024/390、浅色/深色下无横向溢出；检查登录失败与回车单次提交、返回原页、Prompt 新增失败重试、候选表格新增/启停/删除、取消和焦点恢复、策略保存失败重试、证据撤销失败重试、密码校验/失败/成功退出、两个修改密码入口、旧入口重定向和背景透明度。Mock API 请求全部留在本地，浏览器无未捕获异常。
- 本次未调用真实 QQ 账号或在线模型；验证使用原有模型接口的本地测试替身，没有测量真实模型对话质量。临时后端与数据库容器已停止，Mock 保留供查看。
