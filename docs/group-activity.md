# 群聊主动活跃与群管理记忆

## 启用与操作

控制台「群管理 → 活跃群聊」提供独立策略。升级时默认关闭，不依赖违规检测的开关或排除群名单。开启后覆盖当前已加入的群；如只验证少量群，先将其他群加入本页排除名单。

默认连续 120 分钟没有成员消息时触发。计时采集位于插件和相关性判断之前，文字、图片、QQ 表情及插件消费消息均计入。平台重复推送、过期重放、机器人自己、通知、Webhook 和 CronJob 不重置计时。首次发现、启用、恢复连接后至少观察完整阈值。

每轮沉默最多执行一次。成功、静默、失败、取消和投递未知均结束本轮，只有新的成员消息开启下一轮。重启或重连不会清除已处理周期。免打扰默认北京时间 23:00–09:00，支持跨午夜；结束后重新检查资格。

附加提示词只用于主动任务。Agent 在现有 Prompt V2 与本群公共 Memory V2 上下文中选择一句简短文字或现有表情，也可静默。无真人调用者，用户 ID 为 0，不继承最后发言人的个人记忆或管理员身份。仍执行工具授权；消息只能向当前群投递一条，关闭分段，发送尝试失败或回执不明后不补发最终回复。

设置保存失败保留输入。排除群可搜索群名、群号，或输入群号回车。记录支持群、时间范围、状态筛选及分页；详情抽屉显示 Token、工具和实际投递。违规记录的「操作流水」展示该群该成员最近的子操作回执。

## 代码与状态

`internal/groupactivity/runtime.go` 只装配 DAO、Service 和 worker。Agent 通过构造依赖注入群列表、就绪/忙碌状态、执行器与记忆投影。Service 使用 `done/wg` 和幂等 `Close` 管理 30 秒调度及最多两个主动任务。

| 表 | 用途 |
| --- | --- |
| `group_activity_configs` | 单行策略、配置版本与启用时间 |
| `group_activity_states` | 群、ChatArea、观察起点、最近成员消息与已处理沉默周期 |
| `group_activity_receipts` | 按群与平台消息 ID 去重，保留 7 天；旧时间重放另行拒绝 |
| `group_activity_records` | 每轮触发 ID、终态、稳定审计 ID、Token 与证据引用 |
| `group_management_actions` | 独立子操作回执及可重试记忆投影状态 |

Postgres 事务锁住配置，原子更新周期并创建唯一触发记录，同时检查全局两个在途轮次上限与沉默阈值。普通 Agent 循环或待处理消息优先，主动轮次不占用普通 Agent 的并发令牌。成员再次发言立即取消该群主动上下文；每次工具调用和投递前重查周期、策略、免打扰、连接和忙碌状态。过期未完成轮次最终记为 `unknown`，不会自动重发。

`RunGroupActivity` 不伪造平台用户记录，复用 `executeAgent`、Eino 中间件、延迟发送队列、Token 幂等记账和 ChatArea 审计。循环监控与审计标记 `entry=group_activity`。触发任务和附加提示词不参与用户发言统计、词云或偏好提取。成功发送后才创建 Agent 原文证据及工作记忆，媒体仅安全摘要，关联触发、交互、OneBot ID；`allow_extract=false` 防止将机器人随口发言当成事实。Redis 恢复保留该限制。

## 管理回执与 Memory V2

自动处罚、图片刷屏、复读警告、内置解禁及 Agent 群管理工具，在实际执行边界分别记录 warning、recall、mute、unmute、kick、whole_ban、card。来源区分群管自动处理（`groupmgr`）、内置解禁（`groupmgr_command`）和 Agent 工具（`agent_tool`）；流水关联当时的违规记录 ID 或交互/ToolCall ID。Agent 撤回工具在执行前解析消息真实目标群，无法确认区域时不生成成功记忆。工具异常、撤回失败与禁言成功分别保存。禁言统计和公开话术反映真实成功与配置时长。

先保存回执，再通过后台投影建立幂等原文证据和 Memory V2；重试只重做投影，绝不重发 QQ 操作。成功操作形成 30 天群内事件；禁言另写到期状态，解禁写入立即到期的槽位版本以抵御乱序旧回执。事件与状态仅供主 Agent 召回；公开告知消息可作为普通上下文。区域记忆关闭仍保留审计，不创建记忆。

不保留被撤回的违规正文，也不形成永久违规画像。记忆来源引用原文证据；撤销后事件、状态、工作窗口和详情投影共同失效。记录列表和详情只通过当前 ChatArea 的证据投影获取正文。插件沿用自身策略，本功能不采集其他管理员直接在 QQ 客户端的操作。

## 管理 API

以下均位于 `/api/v1` 并要求管理员 JWT，使用统一 `{status,info,data}` 信封。

| 方法与路径 | 行为 |
| --- | --- |
| `GET/PUT /group-mgr/activity/config` | 读写策略，成功返回保存后的配置 |
| `GET /group-mgr/activity/groups` | 群列表、最近成员发言和等待/阻塞状态 |
| `GET /group-mgr/activity/records` | `group_id/status/from/through/limit/offset` 分页；时间为 RFC3339，左闭右开 |
| `GET /group-mgr/activity/records/{id}` | 触发记录与 `audit.events`，感知证据撤销 |
| `GET /group-mgr/activity/actions` | 可按 `group_id/user_id` 查看最近 100 条管理子操作 |

轮次状态：`running/sent/silent/canceled/failed/unknown`。`unknown` 表示可能已投递但没有可信回执。不要据此自动补发。

## 运行和验证

增量自动建表，不修改现有审计、统计或 Memory V2 表语义。关闭功能即可停止后续触发，已完成回执、记忆来源及记录保留。监控 `neo_group_activity_events_total{result}` 的 triggered、canceled、failed、unknown、memory_projection_failed，以及现有审计失败和未完成执行指标。

本地 Mock：在 `web/` 运行 `npm run mock -- --host 127.0.0.1 --port 5189`；演示账号 `admin / Admin123`。数据不发送到 QQ，不调用模型，重启 Mock 恢复样例。

自动测试包含跨午夜免打扰、阈值、重复事件、重连轮次保留、普通聊天优先、取消、部分成功、真实时长、单次投递、管理事件 TTL、乱序解禁、禁用记忆和证据撤销。`TEST_PG_DSN` 与 `TEST_REDIS_ADDR` 启用真实基础设施测试；测试使用独立 schema/前缀，不能指向生产库。执行 Go build、vet、全量及相关 `-race` 测试，前端 typecheck/build 后再由管理员开启少量群试运行。
