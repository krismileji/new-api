# 下游配置参考

本页列出下游功能的环境变量、系统 Option、配置入口、默认值和取值范围。

`CHANNEL_MONITOR_EVENT_WRITER_PERSIST_OVERFLOW` 为已弃用兼容选项，不再控制后台保存。普通监控入队满时可丢样；已进入后台且发布失败的事件在数据库可用时保存待补偿。

## 非流式请求渠道限制

在渠道编辑窗口的“快捷选项”中开启“仅接受流式请求”。开启后，Chat Completions、Completions、Responses、Claude Messages 和 Gemini `generateContent` 的非流式请求不会分配到该渠道；带 `stream: true` 的请求仍可使用。限制同时作用于普通选路、重试和会话亲和。

如果该模型的候选渠道都仅接受流式请求，网关返回 HTTP 503，提示当前分组下该模型暂不支持非流式请求，并建议改用流式请求。如果令牌固定到仅接受流式请求的渠道，网关返回 HTTP 400，提示指定渠道不支持非流式请求。

配置默认关闭，已有渠道无需修改。此开关仅改变渠道选路，不会将非流式请求转换成流式请求，也不改变异步任务接口。

## Codex 联网搜索

在新建或编辑 Sub2API、New API、Codex 渠道时，可在“快捷选项”中设置“支持 Codex 联网搜索”。新建和已有渠道默认开启。上游不支持独立搜索时，关闭此项并保存，渠道的 `setting` 中会写入 `disable_alpha_search: true`。

关闭后，`POST /v1/alpha/search` 在首次选路、会话亲和和重试时都会跳过该渠道。`/v1/responses` 中的 `web_search` 工具和普通对话不受影响。请在同分组、同模型下保留可用的搜索渠道。

如果该模型的候选渠道都不支持独立搜索接口，网关返回 HTTP 503，提示当前分组下该模型暂不支持 Codex 独立联网搜索（`/v1/alpha/search`）。如果令牌固定到已关闭搜索的渠道，网关返回 HTTP 400，提示指定渠道不支持该接口，不会切换渠道。

## 环境变量

下表列出程序默认值。根目录的 [环境变量示例](../../.env.example) 末尾列出自定义功能的可选配置，全部默认注释。直接运行网关时可将需要的配置写入工作目录的 `.env`，个别启动前读取的变量见下表。

仓库的 `docker-compose.yml` 和 `docker-compose.dev.yml` 已从 `.env` 接入 Redis 连接池和监控消费者标识。默认开启连接池隔离，业务、监控写入、监控读取、监控消费池的大小依次为 `50`、`16`、`8`、`8`，监控消费者标识默认为 `new-api-node-1`。多实例共用 Redis 时请分别设置不同的 `CHANNEL_MONITOR_CONSUMER_ID`。

其他自定义变量需要在 Compose 服务的 `environment` 中显式传入，或通过服务的 `env_file` 指定。仅修改 Compose 项目目录的 `.env` 不会把未引用的变量传进容器。修改后重新创建应用容器。已有部署只需保留所需配置，无需用示例覆盖原文件。

| 变量 | 默认 | 范围/说明 | 变更影响 |
| --- | --- | --- | --- |
| `CHANNEL_LOGICAL_GROUP_ENABLED` | `true` | 全局逻辑归组开关 | `false` 时新请求走物理渠道路径，关系和历史保留 |
| `CHANNEL_DAILY_COST_RELIABLE_OUTBOX` | `true` | 成本可靠 outbox | `false` 只作为整批紧急回滚到内存 batcher |
| `CHANNEL_DAILY_COST_CONFIRM_WINDOW_MS` | `0` | [成本投影确认合批](channel-monitor/cost-statistics.md) | 启用 Redis 和可靠成本记录时，单条新消息成功投影后可合并写回确认标记。设为 1～100 毫秒，最多 16 条。其他值关闭，重启生效 |
| `CHANNEL_MONITOR_COALESCE_FUNDING_CACHE_REPAIRS` | `false` | [额度缓存修复合并](channel-monitor/profit.md) | Redis 启用时合并同一键尚未领取的修复记录。所有节点升级且旧恢复任务退出后才能开启，降级前须先关闭并清空合并标记 |
| `CHANNEL_MONITOR_INCOME_GAP_DIR` | 日志目录下的 `channel-monitor-income-gaps` | [收入缺口恢复目录](channel-monitor/profit.md) | 需要可写的持久化存储，多节点必须使用同一共享目录 |
| `CHANNEL_MONITOR_CONSUMER_ID` | 空 | 消费者身份；否则回退 `INSTANCE_ID` / `POD_NAME` / `HOSTNAME` | 多实例必须可区分，避免租约互相覆盖 |
| `CHANNEL_MONITOR_EVENT_WRITER_QUEUE_CAPACITY` | `8192` | 事件发布队列容量 | 队列满时丢弃普通监控样本并计数，不同步兜底 |
| `CHANNEL_MONITOR_EVENT_WRITER_WORKERS` | `1` | 发布 worker 数 | 加大可提高 XADD 吞吐 |
| `CHANNEL_MONITOR_REDIS_HANDLER_TIMEOUT_MS` | `3000` | 单条消费处理超时 | `<=0` 回退 `3000` |
| `CHANNEL_MONITOR_REDIS_PENDING_RETRY_LIMIT` | `3` | 连续 pending 重试轮数 | 达到后让新消息获得一次读取机会；不是坏消息隔离上限 |
| `CHANNEL_MONITOR_REDIS_CONSUMER_WORKERS` | `1` | 消费 worker，最大 `32` | 只影响消费吞吐，不增加聚合器数量 |
| `CHANNEL_MONITOR_REDIS_SHARED_MAX_QUERY_MINUTES` | `1441` | 实时查询最大分钟，硬上限 `1441` | 超出截断窗口 |
| `CHANNEL_MONITOR_REDIS_SHARED_MAX_HASH_FIELDS` | `1000000` | 单 hash 字段上限，硬上限 `2000000` | 超出返回降级 |
| `CHANNEL_MONITOR_REDIS_SHARED_MAX_TOTAL_HASH_FIELDS` | `5000000` | 总字段上限，硬上限 `20000000` | 超出返回降级 |
| `CHANNEL_MONITOR_REDIS_SHARED_MAX_RESPONSE_BYTES` | `268435456` | 响应字节上限，硬上限 `512MiB` | 超出返回降级 |
| `CHANNEL_MONITOR_REDIS_SHARED_MAX_DIMENSION_ENTRIES` | `100000` | 单维度条目上限，硬上限 `100000` | 超出截断 |
| `CHANNEL_MONITOR_REDIS_SHARED_MAX_RESPONSE_DIMENSIONS` | `100000` | 响应维度上限，硬上限 `500000` | 超出截断 |
| `CHANNEL_MONITOR_AGGREGATION_BACKFILL_MAX_CHUNKS` | `1` | 分钟追赶块数，最大 `24` | 启动追赶速度 |
| `CHANNEL_MONITOR_AGGREGATION_BACKFILL_BUDGET_SECONDS` | `10` | 追赶预算，最大 `300` | 超时留下水位 |
| `CHANNEL_MONITOR_AGGREGATION_BACKFILL_YIELD_MS` | `50` | 块间让出，最大 `5000` | 降低数据库压力 |
| `CHANNEL_MONITOR_ADAPTIVE_REFRESH_MIN_INTERVAL_SECONDS` | `10` | `0..3600` | 调度运行时刷新最小间隔，在网关加载 `.env` 前读取，须在启动前传入进程环境 |
| `CHANNEL_SMART_SCHEDULE_ROUTE_SNAPSHOT_MAX_AGE_SECONDS` | `300` | Redis 路由快照最大年龄 | 过期后重新生成快照 |
| `CHANNEL_SMART_SCHEDULE_SCORE_STORAGE` | `inline` | [物理路由评分明细存储](channel-monitor/smart-scheduling.md#评分明细分表) | 单实例且旧进程已退出时可设为 `auto`，HTTP 开始监听后在后台迁移、校验和切换。多节点使用 `dual`、`split` 分步切换。回退前用 `dual` 还原原列 |
| `CHANNEL_STATUS_PROBE_SCAN_INTERVAL_MS` | `1000` | `200..30000`，超出回退 `1000` | 状态探测 worker 扫描间隔 |
| `CHANNEL_GROUP_MONITOR_SCAN_INTERVAL_MS` | `1000` | `200..30000`，超出回退 `1000` | 分组监控 worker 扫描间隔 |
| `CHANNEL_UPSTREAM_MODEL_UPDATE_TASK_ENABLED` | `true` | 上游模型更新任务 | `false` 停止该系统任务 |
| `CHANNEL_UPSTREAM_MODEL_UPDATE_TASK_INTERVAL_MINUTES` | `30` | `<1` 回退 `30` | 上游模型同步频率 |
| `CHANNEL_UPSTREAM_MODEL_UPDATE_MIN_CHECK_INTERVAL_SECONDS` | `300` | 单渠道最小检查间隔 | 避免频繁打上游 |
| `RELAY_RESPONSE_HEADER_TIMEOUT` | `1800` | 进程启动时的传输层响应头超时（秒） | 管理端 Option `RelayResponseHeaderTimeoutSeconds` 可再覆盖为 `0..600`，`0` 表示不额外限制 |
| `CHANNEL_MONITOR_REPLAY_RETENTION_SECONDS` | `600` | `120..86400` 秒 | 监控 Stream 已确认尾部的恢复保留期，仍保护 pending 和未读消息 |
| `REDIS_POOL_SIZE` | `10` | 正整数，非正值用默认 | 业务连接池，关闭隔离时由所有角色共用 |
| `REDIS_CLIENT_POOL_ISOLATION` | `true` | 业务、监控写、读、消费连接池隔离 | 仍连接同一 Redis；关闭后共享业务池 |
| `REDIS_MONITOR_WRITE_POOL_SIZE` | `4` | 正整数，非正值用默认 | 监控发布连接池 |
| `REDIS_MONITOR_READ_POOL_SIZE` | `8` | 正整数，非正值用默认 | 监控查询连接池 |
| `REDIS_MONITOR_CONSUMER_POOL_SIZE` | `4` | 优先本项，其次 `REDIS_CONSUMER_POOL_SIZE` | 消费连接池，普通监控和成本消费者共用此角色 |
| `TOKEN_AUTO_DISABLE_JOURNAL_DIR` | `SQLITE_PATH` 同级的 `token-auto-disable-journal` | 可写持久化目录 | API Key 自动禁用在数据库保存前的本地恢复记录，容器需挂载 |

未启用 Redis 时，实时监控和请求级余额预估不可用，已保存的数据库历史仍可查询。功能依赖见[使用指南](integration-guide.md)。

## 渠道监控 Option

通过 Root 接口 `PUT /api/channel_monitor/settings` 更新。并发修改智能调度配置时，请求必须带当前 `smart_schedule_control_revision`，否则返回“渠道监控设置已被其他请求修改，请刷新后重试”。

### 上游同步与自动处置

| Option | JSON 字段 | 默认 | 范围 |
| --- | --- | --- | --- |
| `ChannelMonitorRoundTimeoutMinutes` | `round_timeout_minutes` | `3` | 单轮实际执行时限，1 至 1440 分钟 |
| `ChannelMonitorAutoUpdateIntervalMinutes` | `auto_update_interval_minutes` | `0` | `0..525600`，`0` 关闭定时更新 |
| `ChannelMonitorAutoUpdateRetryCount` | `auto_update_retry_count` | `3` | `0..10` |
| `ChannelMonitorAutoUpdateRetryDelaySeconds` | `auto_update_retry_delay_seconds` | `0` | `0..600` |
| `ChannelMonitorAutoUpdateConsecutiveFailureLimit` | `auto_update_consecutive_failure_limit` | `10` | `0..100`；`0` 表示不因连续失败停止自动更新 |
| `ChannelMonitorAutoDisableFailureRounds` | `auto_disable_failure_rounds` | `3` | `1..100`，开启更新失败自动禁用时按渠道累计 |
| `ChannelMonitorSyncFailureAlertThreshold` | `sync_failure_alert_threshold` | `3` | `1..100`；整轮任务与渠道同步分别统计的连续失败告警次数 |
| `ChannelMonitorAutoDisableOnUpdateFailure` | `auto_disable_on_update_failure` | `false` | 连续失败或超时达到自动禁用轮数后禁用渠道 |
| `ChannelMonitorAutoEnableOnCostRatioRecovery` | `auto_enable_on_cost_ratio_recovery` | `false` | 只恢复因成本倍率禁用的渠道 |
| `ChannelMonitorAutoEnableOnBalanceRecovery` | `auto_enable_on_balance_recovery` | `false` | 只恢复因余额禁用的渠道 |
| `ChannelMonitorUpstreamRequestTimeoutSeconds` | `upstream_request_timeout_seconds` | `30` | `1..600` |
| `ChannelMonitorChannelConcurrencyWaitSeconds` | `channel_concurrency_wait_seconds` | `1` | `0..600` |
| `ChannelMonitorGroupCoefficients` | 分组视图中的系数 | 缺失按 `1` | `>=0` |
| `ChannelMonitorChannelOrder` | 页面人工顺序 | 空 | 只影响监控页排序 |

邮件通知：

| Option | 默认 | 说明 |
| --- | --- | --- |
| `ChannelMonitorEmailNotificationEnabled` | `false` | 总开关 |
| `ChannelMonitorNotificationEmail` | 空 | 必须是合法邮箱 |
| `ChannelMonitorEmailNotificationTypes` | 全部类型 | `ratio_change`、`balance_warning`、`channel_disabled`、[`api_key_auto_disabled`](channel-monitor/token-auto-disable.md#管理员邮件通知)、`group_membership_removed`、`upstream_sync_failed`、`task_failed`、`smart_schedule_failed`、`monitoring_health` |

### 保留与清理

超级管理员在「渠道监控设置 → 数据保留」中设置日成本、业务日统计、已投递监控事件和用量报表。其余项目按用途折叠，原有各项天数继续生效。缩短期限或重新启用自动清理时，面板会在保存前要求确认。

监控任务不会删除消费日志（`logs`），请使用原有手动清理入口。调整用量报表周期会改变趋势、排行和流量图的可查时间，不会修改余额。审计日志单独设置，填 0 永久保留。监控事件、请求统计快照、用量报表、审计日志每表每批最多 1000 行，每轮每表最多 5000 行。达到上限或用完预算后按续跑间隔继续。

| Option | 默认天数/值 | 说明 |
| --- | --- | --- |
| `ChannelMonitorCostRetentionDays` | `30` | 按北京时间保留日成本、明细、已结算收入及已完成且对账一致的回填记录 |
| `ChannelMonitorEventOutboxRetentionDays` | `7` | 已投递且没有租约的监控事件，范围 3 到 3650 天 |
| `QuotaDataRetentionDays` | `180` | 全站用量报表，按北京时间整日保留，填 0 永久保留 |
| `AuditLogRetentionDays` | `0` | 全站审计日志，默认永久保留。可设 90 到 3650 天，独立的 ClickHouse 日志库不支持此项自动清理 |
| `ChannelMonitorCostOutboxRetentionDays` | `30` | 已处理成本事件，范围 7 到 3650 天，由成本后台任务独立清理 |
| `SubscriptionPreConsumeRetentionDays` | `7` | 订阅预扣记录，范围 7 到 3650 天，由订阅重置任务独立清理 |
| `ChannelMonitorRouteMetricRetentionDays` | `30` | 路由分钟 |
| `ChannelMonitorDurationBucketRetentionDays` | `30` | 首字分桶 |
| `ChannelMonitorDailyMetricRetentionDays` | `30` | 业务日汇总、恢复检查点、分组缓存率历史及已完成或跳过的请求统计快照。范围 `2..3650`，按北京时间整日保留 |
| `ChannelMonitorApiKeyMetricRetentionDays` | `7` | API Key 分钟 |
| `ChannelMonitorExecutionDetailRetentionDays` | `3` | 调度执行明细 |
| `ChannelMonitorTaskRetentionDays` | `7` | 通用任务 |
| `ChannelMonitorRatioMonitorTaskRetentionDays` | `7` | 倍率任务 |
| `ChannelMonitorSmartScheduleTaskRetentionDays` | `7` | 调度任务 |
| `ChannelMonitorSmartScheduleProbeTaskRetentionDays` | `3` | 智能探测任务 |
| `ChannelMonitorCleanupTaskRetentionDays` | `7` | 清理任务 |
| `ChannelMonitorChannelTestTaskRetentionDays` | `7` | 连通性测试任务 |
| `ChannelMonitorModelUpdateTaskRetentionDays` | `7` | 模型更新任务 |
| `ChannelMonitorRatioHistoryRetentionDays` | `365` | 倍率历史 |
| `ChannelMonitorStatusProbeHistoryRetentionDays` | `7` | 状态探测历史 |
| `ChannelMonitorGroupMonitorRetentionDays` | `7` | 分组探测执行明细；缓存率历史随业务日统计清理 |
| `ChannelMonitorCleanupEnabled` | `true` | 控制监控清理任务及其续跑。成本事件、订阅预扣和全局系统任务独立执行 |
| `ChannelMonitorCleanupBatchSize` | `1000` | 单批删除行数 |
| `ChannelMonitorCleanupBudgetSeconds` | `10` | 单轮预算 |
| `ChannelMonitorCleanupContinuationSeconds` | `60` | 超预算后继续等待 |
| `ChannelMonitorCleanupIntervalMinutes` | `1440` | 清理间隔 |

### 智能调度

| Option | 默认 | 范围 |
| --- | --- | --- |
| `ChannelMonitorSmartScheduleEnabled` | `false` | 总开关 |
| `ChannelMonitorSmartScheduleGroupPolicies` | `[]` | 每组一条策略，最多 `100` 组 |
| `ChannelMonitorSmartSchedulePerformanceWindowMinutes` | `60` | `1..1440` 分钟 |
| `ChannelMonitorSmartScheduleRealtimeRetentionMinutes` | `60` | `5..1440` 分钟；有效保留还会覆盖策略所需窗口 |
| `ChannelMonitorSmartScheduleRealtimeSampleLimit` | `20000` | `1000..200000`，达到上限会截断旧样本并报告覆盖限制 |
| `ChannelMonitorSmartScheduleRateLimitCooldownSeconds` | `30` | `0..300` |
| `ChannelSmartScheduleControlRevision` | 自动生成 | 乐观并发 |

分组策略 JSON 的默认值和算法见[调度算法](channel-monitor/scheduling-algorithm.md)。

### 错误处理

| Option | 默认 | 限制 |
| --- | --- | --- |
| `ChannelMonitorErrorMessageMapping` | 空 | JSON 对象，最多 `100` 条；键是上游错误码或 HTTP 状态码，最长 `128`；值是用户可见消息，最长 `4096` |
| `ChannelMonitorErrorMessageWhitelist` | 空 | 最多 `32` 个错误码/状态码，命中后跳过用户侧错误处理，并排除智能调度失败样本与保护；普通统计仍记录真实失败 |
| `ChannelMonitorErrorMessageKeywords` | 空 | 每行一个关键字，最多 `32` 个，每个最长 `128`，大小写不敏感子串屏蔽 |
| `ChannelMonitorRetryIncludeKeywords` | 空 | 每行一个关键字，最多 `32` 个、每个最长 `128` 字符；命中原始错误内容时允许跨渠道重试，受正常次数及禁止重试规则限制 |
| `ChannelMonitorRetryExcludeKeywords` | 空 | JSON 字段 `retry_exclude_keywords`；每行 `关键字` 或 `关键字 => HTTP 状态码`，最多 `32` 条，每个关键字最长 `128`；命中原始错误内容（含 `status_code`）后停止重试，可将客户端响应状态码改为 `400..599` |

无效的已保存映射在请求时被忽略，不会把上游失败变成网关新错误。管理员日志保留原始错误。

“渠道监控设置 → 错误处理 → 不重试关键字”全局作用于所有渠道。填写 `channel does not support /v1/alpha/search => 400` 可让该错误即使原始状态为 HTTP 500，也停止重试并向客户端返回 HTTP 400；不写 `=> 400` 则保留原始状态。规则在错误映射和屏蔽前匹配，适用于普通请求和任务提交，优先于状态码和同渠道快速重试规则。多项命中时以首项为准；状态码覆盖仅改变客户端 HTTP 响应，管理员日志与渠道保护仍使用原始错误。已保存的关键字配置若无效，运行时忽略整份配置。

### 本地探针

| Option | 默认 | 范围 |
| --- | --- | --- |
| `ChannelMonitorProbeResponseEnabled` | `false` | 总开关 |
| `ChannelMonitorProbeResponseAllowedIPs` | 空 | 最多 `64` 个 IP，总长 `4096`；空表示不限制。配置非法时运行时关闭探针 |
| `ChannelMonitorProbeResponseRules` | 从旧单组配置或默认值读取 | `1..32` 组输入输出的 JSON 数组；`match_input` 与 `response_text` 一一对应，最长分别为 `4096`、`16384`，匹配输入不能重复 |
| `ChannelMonitorProbeResponseMatchInput` | `hi` | 非空，最长 `4096` |
| `ChannelMonitorProbeResponseText` | `Hi. What are you working on?` | 非空，最长 `16384` |
| `ChannelMonitorProbeResponseMinDelayMilliseconds` | `500` | `0..600000`，不能大于最大延迟 |
| `ChannelMonitorProbeResponseMaxDelayMilliseconds` | `2000` | `0..600000` |
| `ChannelMonitorProbeResponseInputTokens` | `4387` | `0..1000000` |
| `ChannelMonitorProbeResponseCacheWriteTokens` | `0` | `0..1000000` |
| `ChannelMonitorProbeResponseCachedTokens` | `3840` | `0..1000000` |
| `ChannelMonitorProbeResponseOutputTokens` | `14` | `0..1000000` |

### 其他

| Option | 默认 | 说明 |
| --- | --- | --- |
| `RelayResponseHeaderTimeoutSeconds` | `0` | 管理端覆盖，`0..600`；`0` 表示不额外限制等待上游响应头 |
| `GroupRatio` | 上游分组倍率 | 渠道监控分组视图和策略会更新该 Option，并同时推进经济修订号 |

## 逻辑归组

全局开关是环境变量 `CHANNEL_LOGICAL_GROUP_ENABLED`。组和成员通过[逻辑归组](channel-logical-group/README.md)的独立接口管理，变更需携带当前 revision，旧版本返回 `409`。

## 分组说明

`GroupDescriptions` 通过既有 `/api/option/` 保存“分组名 → 说明”JSON，默认缺省时从 `UserUsableGroups` 补齐。取消用户可选不再删除独立说明；它不扩大普通用户可用分组。详情见[分组说明保留](group-pricing-descriptions.md)。

## 配置变更影响

- 修改分组倍率或成本换算会更新经济修订号，旧调度任务不能用过期经济数据写回。
- 修改智能调度策略或总开关会推进 control revision，并可能清理临时流量。
- 修改清理保留期不会立刻删数据，下一轮清理任务按新截止时间删除。
- 修改探针 Allowed IPs 为非法值时，运行时关闭本地探针，避免误命中。
- 关闭逻辑归组或禁用单个逻辑组只影响新请求，不回放已经冻结的探测和调度任务。

## 独立功能配置

这些配置不属于 `PUT /settings` 的全局 Option，须使用各自入口及修订号：

| 配置 | 保存/查询入口 | 主要字段或约束 |
| --- | --- | --- |
| 上游与余额策略 | `/channel/:id/upstream` | 倍率/余额源、换算、同步开关、预警与自动禁用阈值 |
| 上游账户 | `/upstream_accounts` | 共享余额与认证、关联成员、刷新间隔；间隔 0 不停止独立自动任务 |
| 共享请求与变量 | `/variable_groups` | 独立请求及变量映射、代理、超时、刷新策略、引用保护 |
| 独立自动任务 | `/automations` | 检查间隔、指标源、规则、冷却、每日次数、关联渠道；主节点每 30 秒分发到期检查 |
| 单渠道限额 | `/channel/:id/concurrency` | 并发、RPM 均为 0..100000，0 不限；共享组上限另行生效 |
| 共享限流组 | `/limit-groups` | 最多 128 组、每组 64 渠道/8 等级；在线更新保留渠道当前计数 |
| 渠道探测策略 | `/channel/:id/probe-policy` | `auto_probe_disabled`、`small_input_response_enabled`、阈值/文本、独立 `probe_policy_revision` |
| 状态探测 | `/status/channel/:id/config` | 模型、周期、展示窗口、记录样本；周期 30..86400 秒，记录样本至少 60 秒 |
| 分组监控 | `/group_monitor/settings` | 分类与分组、全局和各组 `enabled`、周期与展示窗口、`show_cache_rate`（默认 false）、`cache_min_context_k`（默认 0，整数 0..1000 K tokens） |
| [API Key 自动禁用](channel-monitor/token-auto-disable.md) | `/token_protection/settings` | 默认关闭，最多 64 条规则。单实例，关闭不解除已有禁用。启用时自动将触发正文保存到 Redis，默认 7 天、每项 64 KB，默认不额外保存原始报文 |

上表路径均相对 `/api/channel_monitor`。具体请求方法、字段和恢复条件见[功能索引](channel-monitor/README.md)。分组缓存率使用配置的展示周期；渠道小输入响应与全局 `ChannelMonitorProbeResponse*` 配置是两套独立功能。
