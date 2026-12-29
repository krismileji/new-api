# Codex 与 Claude Code 长上下文中继优化方案

**本地已完成长请求处理、流式写出、利润查询和订阅预扣优化，尚未部署。** 12 月 29 日在线上 4 核、约 8 GiB 的主机上观察到，首次输出的等待主要发生在发起上游请求之后。持续百并发、实际磁盘负载和客户端首字收益仍需验证。

## 待确认事项

| 事项 | 建议 | 确认前的处理 |
| --- | --- | --- |
| 线上容量与发布 | 已核实本机资源，镜像标签未标明提交版本。确认部署提交、总实例数、同规格隔离副本及排空窗口 | 保持生产版本和资源参数，按第 3 节补测高峰，在隔离环境做第 5 节持续压测 |
| 新会话分流 | 若某模型长时间集中在满载渠道，确定可接管的渠道、成本上限和允许的流量比例 | 保留现有顺序、亲和规则和缓存绑定 |
| 429 原地重试 | 仅在持续出现上游 429 且有备用容量时，评估将额外重试从当前值降至 1 次。该配置影响所有匹配策略 | 不改全局重试次数、间隔、冷却或等待时长 |

本地实现没有更换分词依赖，没有跨用户或跨请求缓存正文。原有 Token 计数、小输入响应开关、透传开关和计价规则保持原值。

## 12 月 29 日线上只读复测

北京时间 13:46～13:56，观察现有生产版本的自然流量。未压测、探测上游、部署或改配置。渠道监控三次快照分别为 277 RPM / 53 并发、272 / 59、222 / 54。RPM 包含上游重试和探测。页面提示部分统计不完整，渠道间的模型和流量构成也不同，不能据此直接调整权重。

**首帧延迟。** 13:51:02～13:56:04，同一个进程的中继直方图按桶取差。1,298 次首次出站均来自 Responses。准入平均 0.79 ms，无满载等待记录，1,297 次复用了连接。首次出站前平均 192 ms，其中入口到缓存输入平均 93 ms，Token 估算 36 ms，预扣 54 ms。首次出站到识别流式输出平均 8.12 秒，包含上传、网络和上游处理。

| 解压后请求体 | 首次出站样本 | 入口到首次出站均值 | 入口到首帧写出均值 | 首帧写出 P95 桶上界 | 超过 20 秒 / 首帧样本 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 小于 64 KiB | 400 | 58 ms | 8.77 秒 | 20 秒 | 9 / 397 |
| 64 KiB 至不足 1 MiB | 552 | 148 ms | 7.06 秒 | 15 秒 | 8 / 557 |
| 1 MiB 至不足 4 MiB | 273 | 319 ms | 7.39 秒 | 15 秒 | 4 / 271 |
| 至少 4 MiB | 73 | 785 ms | 18.96 秒 | 45 秒 | 22 / 69 |
| 合计 | 1,298 | 192 ms | 8.29 秒 | 20 秒 | 43 / 1,294 |

首帧按网关首次成功写出有效数据计，可能是工具调用，客户端实际看到文字的时间未测。跨窗口请求和缺少事件会使各阶段样本数不同。窗口内记录 3 次再次出站、1,290 次完成、2 次取消，未新增失败记录。没有足够的 Claude 长请求供对照。

至少 4 MiB 的请求占窗口内首帧样本的 5.3%，占等待超过 20 秒样本的 51.2%。从 00:40:34 累计到 13:56:04，同一进程的 Responses 中这两项分别为 8.2%（9,293 / 113,615）和 36.5%（2,134 / 5,841）。下一步按同模型、同渠道和缓存命中情况分组，分别比较输入接收、上传和上游输出耗时。保留会话亲和与上下文内容。

**资源与磁盘。** 网关、MySQL、Redis 容器均健康，重启计数均为 0。主机可用内存约 1.9～2.6 GiB，根盘使用率 72%。有间歇换页。13:52:06～13:55:25 的主机 CPU 计数差显示空闲约 52.4%，I/O 等待约 20.3%。上述 5 分钟中，Go 进程累计分配折合约 271 MiB/s，GC 122 次。评估本地改动时应同时比较每请求分配和长流存活堆。

13:52:56 读取的最近 4,000 行应用日志中有 13 条慢 SQL 标记，9 条对应渠道利润分组统计，最长约 13.45 秒。打开监控页本身可能触发该查询。先在隔离环境对照有无概览查询时的数据库读取、提交耗时、预扣 P95 和 I/O 等待，现有数据不足以归因。暂不扩大连接池、调整持久化或修改全局重试。

## 本轮实现与验证

### 线上复测后的增量优化

**监控查询保留原时效。** 无明细筛选的渠道和每日利润查询，先按天、渠道汇总收入，再与权威日成本合并。指定渠道时，收入、日成本和自用成本均提前限定渠道。明细筛选继续使用逐笔数据。未增加缓存、索引、后台写入或数据迁移。排序、分页、仅看亏损、收入或成本单边存在、自用收入排除和待确认状态均在独立库验证。

下表为同一台本地机器、同一份数据的全渠道查询耗时。每库写入单日 10 万条模拟已结算收入和 23 个渠道的日成本，第一页上限 200，按利润降序。预热后交替运行原版与候选版各五次，取中位数。计时包含完整利润查询，不含数据准备。对照组使用本轮开始前的 `controller/channel_monitor_profit.go`。原版和候选版均核对了总收入、总成本、渠道数量及单渠道范围。

| 本地数据库 | 原版 | 候选版 | 耗时降幅 |
| --- | ---: | ---: | ---: |
| MySQL 8.2.0 | 409.9 ms | 144.0 ms | 64.9% |
| PostgreSQL 16.16 | 104.1 ms | 20.7 ms | 80.1% |
| SQLite 3.50.4 | 253.6 ms | 86.8 ms | 65.8% |

单个小渠道的查询变化较小。三库均为隔离测试库，未模拟生产磁盘竞争。线上曾出现的 13.45 秒慢查询和约 20% I/O 等待仍需发布后对照。

- **前端请求。** 利润详情第 2 页反向排序时，查询从 3 次减到 1 次，切换仅看亏损从 2 次减到 1 次。日期变更和手动刷新仍会更新表格和趋势。渠道监控相关 14 个测试文件的 100 例通过，类型检查、格式、lint 和生产构建通过。
- **Responses 输入。** 解析外层数组时临时借用原始 JSON，返回的名称、文本和媒体地址保持独立。针对约 4 MiB 的工具输出，构造 Token 计数素材的三轮中位累计分配从 12.30 降至 8.22 MiB，减少 33.2%。该指标仅覆盖素材构造，不能与下方前置处理数据直接相加。
- **订阅预扣。** 首次预扣复用锁内更新后的周期，追加预扣复用同一事务已锁定的订阅记录。SQLite 夹具内的 GORM 语句数分别从 12 降至 11、从 7 降至 6，钱包路径仍为 4 和 5。未更改事务边界、限额、退款或计价规则。

### 初次中继优化

与 `d0f8fbb9d` 对照，本轮采用[单次计数内的片段复用](tokenkit/long_text.go)。保留原有长片段切分，至少 4 KiB 的文本段才尝试复用。只在当前两种编码都不会跨越的边界拆分，每段最多保存 2,048 个不同片段的计数，命中率低时剩余文本整段计算。第 2 节的临时依赖实验未并入代码。

| 本地对照项目 | 修改前 | 本轮实现 |
| --- | ---: | ---: |
| Codex 约 256 KiB，前置处理 | 18.2 ms、19.6 MiB | 3.8 ms、3.3 MiB |
| Codex 约 1 MiB，前置处理 | 73.8 ms、78.9 MiB | 15.2 ms、13.4 MiB |
| Claude 约 1 MiB，非透传前置处理 | 14.1 ms、13.2 MiB | 13.4 ms、12.2 MiB |
| 约 1 MiB 的两协议混合流，100 条流同时暂停时存活堆增量 | 173.3 MiB | 173.2 MiB |

前三项使用第 2 节环境和固定工具输出，原版和候选版交替测三轮，取中位数，MiB 表示单请求累计分配。重复代码多的样本收益较大。另取约 1 MiB 不同 Go 源文件，仅测分词，累计分配约从 67 降至 37 MiB。末项使用突发到达的模拟上游。减少分配有助于降低 GC 压力，长流仍持有的堆内存变化很小。

- **分词与准入。** 两种编码分别用 590 组输入对照原版，覆盖源码、ASCII 字节组合、Unicode 和长连续片段，计数一致。小输入估算按当前请求的模型、协议、类型和序列化正文摘要复用，保留实时策略查询。约 1.14 MiB 的两次检查，在相同新版分词器下独立估算和复用分别分配 32.7、18.6 MiB。重复检查仍需序列化并核对摘要。
- **读取与输出。** 对 64 KiB 至 4 MiB 的长度提示分阶段分配，仍按实际读取量执行上限检查。模型检查跳过长字符串内容，保留转义和重复键验证。Claude 仅在透传时省去历史消息和工具的深拷贝。两种原生 SSE 文本事件从每帧四次写入合为一次，每帧仍立即刷新。
- **集成验证。** 隔离测试使用 SQLite 3.50.4、MySQL 8.2.0、PostgreSQL 16.16 与 Redis 8.8.0。原版和候选版各通过 21 个 HTTP 用例，预扣、结算、失败退款和重试正文一致。
- **并发复测。** PostgreSQL 与 Redis 下每 120 ms 发起一次约 256 KiB 的请求，两协议各半。两版交替各测三轮，每轮 100 条流，600 条全部完成。每轮核对 100 条消费日志、钱包和令牌扣款及并发归零。首个 HTTP 响应头的 P95 原版为 43.6、40.7、39.7 ms，候选版为 71.0、19.9、27.4 ms。首轮同时有编译任务，后两轮未复现变慢，仍需线上观察。测试上游在同步点等待所有流到齐，未启动监控事件消费者，出现过监控样本丢弃提示。响应头时间不能代替用户可见首字，也不能从该测试推断持续容量。

### 上游文件改动范围

| 上游已有文件 | 修改原因 |
| --- | --- |
| `tokenkit/tokenizer.go`、`tokenkit/tokenkit_test.go` | 在原长片段切分处接入请求内复用，对照完整编码和原切分结果。新增实现独立放在 `tokenkit/long_text.go` |
| `common/body_storage.go`、`common/body_storage_test.go` | 在现有磁盘分流和读取上限之间利用长度提示，验证短读、解压超限和磁盘切换 |
| `middleware/distributor.go`、`middleware/distributor_test.go` | 在共用的模型键计数器内加速扫描，验证内存与磁盘分块的转义和重复键 |
| `relay/claude_handler.go`、`relay/request_clone_test.go` | 在复制前确定透传路径，验证原始字节和切换为非透传渠道后的重试 |
| `relay/helper/common.go`、`relay/helper/stream_scanner_test.go`、`relay/channel/openai/relay_responses_billing_test.go` | 两种协议共用的事件写出入口合并写入，验证转义和短写。断连测试按字节位置注入故障，保留各位置的用量断言 |
| `relaykit/dto/openai_request.go`、`relay/request_clone_test.go` | 从 Responses 数组解析入口消除工具输出的临时复制，用宿主编解码器验证返回值独立性及内存分配 |
| `model/subscription.go` | 只有内部预扣方法持有锁内重置后的订阅记录。由该方法返回周期，公开接口保持不变 |

### 可复跑检查

从仓库根目录执行下列 PowerShell 命令。三库用例用 `TEST_MYSQL_DSN` 和 `TEST_POSTGRES_DSN` 指向独立临时库，未配置时会跳过相应分支。

```powershell
$env:GOMAXPROCS = '4'
$env:GOWORK = 'off'
Push-Location tokenkit
go test -count=1 ./...
go build ./...
go test -run '^$' -bench '^BenchmarkCountCodeContext$' -benchmem -count=3 .
Pop-Location
go build ./...
go test -count=1 ./common ./middleware ./relay ./relay/common ./relay/helper ./relay/channel/codex ./relay/channel/openai ./relay/channel/claude ./relay/requestplugin
go test -count=1 ./controller ./service -run 'Test(ChannelSmallInput|ResponsesWS|AcquireRelayChannelConcurrency|RelayStage|RelayLocalResponse|RelayRetry|RelayFastFailure|RelaySlowFailure|TryTiered|BuildTieredTokenParams|ResponsesUsage|TextQuota)'
go test -count=1 -v ./controller -run '^TestRelayLocalResponseDoesNotSampleUpstreamPerformance$'
go test -run '^$' -bench '^Benchmark(CreateBodyStorageFromReader|JSONModelRouting|ChannelSmallInputAdmission|StreamEvent)$' -benchmem -count=3 ./common ./middleware ./service ./relay/helper
```

上述命令复跑仓库内的回归和分项基准。三库长请求与 100 并发 HTTP 对照另用仓库外临时夹具，通过 `go test -c -overlay=<临时映射> -o <测试程序> ./controller` 构建，再用 `-test.run=^TestLocalLongHTTP$` 和 `-test.run=^TestHundredLocalHTTP$` 分别执行。前置对照同样使用临时映射在出站前截取报文，避免调用外部服务。

### 增量验证命令与结果

以下检查通过。利润矩阵分别设置 `CHANNEL_MONITOR_CONSISTENCY_DIALECT` 为 `sqlite`、`mysql`、`postgres`。SQLite 用 `CM_UPGRADE_SQLITE_PATH` 指向路径含 `cm-consistency-verification` 的临时文件。另两库分别设置 `SQL_DSN` 指向本机独立的 `new_api_cm_schema_analytics`。**矩阵会清空测试表，只使用可丢弃的测试库。** 预扣测试使用 `TEST_COST_BACKLOG_MYSQL_DSN`、`TEST_COST_BACKLOG_POSTGRES_DSN`，退款测试使用 `TEST_MYSQL_DSN`、`TEST_POSTGRES_DSN`，均为本机独立的 `new_api_cost_backlog_test`。三库版本同上。利润查询和预扣使用主库，未改变独立日志库行为。

```powershell
$env:GOWORK = 'off'
go test -count=1 -v ./controller -run '^TestChannelMonitorAnalyticsReadDatabaseMatrix$'
go test -count=1 -v ./model -run '^TestChannelMonitor(IncomeReservationDatabase|IncomeRefundPreservesSubscriptionPeriodAndMissingRecords|IncomeSubscriptionRefundPeriods|SubscriptionSettlementCap|IncomeIndependentReservationsDoNotWaitForBatchLocks|IncomeConcurrentZeroReservations|IncomeBatchReservationsCannotOverspend)$'
go test -count=1 -v ./model -run '^(TestRefundSubscriptionPreConsumeDatabaseMatrix|TestChannelMonitorIncomeInitialTaskFundingIsAtomic|TestChannelMonitorIncomeRetentionAllowsLateTaskBilling)$'
Push-Location relaykit
go build ./...
go test ./dto
Pop-Location
go build ./...
$env:GOMAXPROCS = '4'
go test -count=3 -run '^TestResponsesParsedInputOwnsValues$' -bench '^BenchmarkResponsesToolOutputMeta$' -benchmem ./relay
Push-Location web
bun run test src/features/channel-monitor/components/__tests__/analytics- src/features/channel-monitor/components/__tests__/profit src/features/channel-monitor/lib/__tests__/query-options.test.ts --maxWorkers=3
bun check -b
Pop-Location
```

上述利润矩阵验证结果正确性。10 万笔对照另用临时 Go overlay 扩展相同矩阵，使用 `go test -c -overlay=<临时映射> -o <测试程序> ./controller` 分别构建两版。订阅 SQL 条数另用临时 overlay 在 `TestChannelMonitorIncomeReservationDatabase/sqlite` 中计数。

## 1. 先做什么

| 顺序 | 判断依据 | 动作与验收重点 |
| --- | --- | --- |
| P0 · 首帧延迟 | 线上出站后等待占主导，至少 4 MiB 的请求集中贡献长尾 | 优先比较同模型、同渠道和缓存条件下的首帧，按第 3 节补测高峰和客户端首字 |
| P0 · 磁盘等待 | CPU 有余量，仍有持续 I/O 等待和监控页慢查询 | 在隔离库对照概览查询开销，分别评估读负载和持续写入 |
| P0 · Codex 分词 | 约 1 MiB 的代码请求中，Token 计数分配约 69 MiB，占所测前置路径的 88% | 降低分词临时分配，逐条验证计数和账务一致 |
| P0 · 小输入检测 | 渠道已开启小输入响应，且同一份长输入被多次检查 | 优先复用本次请求的估算结果，保留每次渠道策略检查。功能未开启时跳过 |
| P1 · 上游调度 | 可比样本确认渠道差距，或满载、429 集中 | 确认后再试验新会话分流，观察缓存命中和重试等待 |
| P1 · 请求体与复制 | Claude 长输入占比高，或分词优化后分配仍偏高 | 单独验证读取、透传和重试快照的收益 |
| P2 · 流式写出 | 大量小帧下，写出在 CPU 采样中占比仍高 | 减少单个事件内的格式化和写入，保持逐事件刷新 |

本轮不预设扩容，不直接扩大 HTTP、Redis 或数据库连接池。先核实线上版本和配置。若同一时段存在明显磁盘等待、持续换页或预扣耗时上升，同时按[原服务器方案](PERFORMANCE_OPTIMIZATION_PLAN.md#41-先做只读检查)复测。

## 2. 前期依赖实验与适用范围

2026 年 12 月 29 日，基于 `d0f8fbb9d`，Windows、i5-12600K、Go 1.26.12、`GOMAXPROCS=4`。使用中英文代码、工具调用、工具结果和历史消息构造固定请求，开启 Token 计数。前置实验覆盖请求体读取、路由字段解析、校验、计数、重试快照及出站报文准备。未覆盖真实鉴权、数据库、Redis、完整渠道选择、资金预扣、网络和模型推理。

### 单请求前置处理

下表取三轮基准的中位数。实验版仅在临时依赖副本中改动分词计数路径，复用匹配过程中的临时状态。Claude 行仅列基线。

| 协议与请求体 | 当前耗时 | 实验耗时 | 当前累计分配 | 实验累计分配 |
| --- | ---: | ---: | ---: | ---: |
| Codex Responses，约 256 KiB | 18.4 ms | 11.1 ms | 19.6 MiB | 4.2 MiB |
| Codex Responses，约 1 MiB | 72.2 ms | 43.5 ms | 78.9 MiB | 16.7 MiB |
| Claude Messages，约 256 KiB | 3.6 ms | — | 3.4 MiB | — |
| Claude Messages，约 1 MiB | 14.0 ms | — | 13.2 MiB | — |

### 100 条并发流

两种协议各 50 条，模拟上游每条返回 1,000 个文本增量。均匀场景每 120 ms 发起一次，突发场景每 1.2 秒同时发起 10 次。每条流到第 500 次刷新时暂停，全部到齐后测量 GC 后存活堆增量，再恢复并核对终态和用量。这只模拟了约 12 秒的到达过程，未验证持续吞吐。

| 场景 | 当前实现 | 实验实现 |
| --- | ---: | ---: |
| 均匀到达，约 1 MiB，Responses 前置 P95 | 73.6 ms | 46.8 ms |
| 突发到达，约 1 MiB，Responses 前置 P95 | 154.0 ms | 96.3 ms |
| 均匀到达，约 1 MiB，混合流量平均累计分配 | 47.4 MiB/请求 | 16.2 MiB/请求 |
| 均匀到达，约 1 MiB，100 条流存活堆增量 | 173.1 MiB | 173.1 MiB |
| 均匀到达，约 256 KiB，100 条流存活堆增量 | 49.6 MiB | 49.5 MiB |

**分词优化主要降低分配速率，有助于减轻 GC 压力。** 按上述 1 MiB 混合样本折算，500 RPM 对应的累计分配速率约从 395 降至 135 MiB/s。流式阶段的存活堆几乎不变，进程常驻内存和整机 CPU 降幅需要另测。本地测得的前置耗时改善为几十毫秒，用户首字若需等待数秒，仍要排查排队和上游耗时。

## 3. 高峰期如何定位

1. 记录实际镜像版本、CPU 与内存限制、请求协议和包体分布、渠道限额、小输入开关、亲和与重试设置。核对[12 月 21 日采样](PERFORMANCE_OPTIMIZATION_PLAN.md#1-线上基线)之后哪些优化已经部署。历史样本中主渠道首字约 11 秒、I/O 等待 18%～34%，本轮需要重新测量。
2. 超级管理员在同一实例每隔 10 分钟读取一次 `GET /api/performance/stats?relay=1`，连续四次得到三个窗口。保留 `data.relay_stages`、`data.memory_stats` 和同期 CPU、RSS、换页、I/O 等待、上游 429、最终成功率及缓存命中率。仅采集统计值，无需抓取用户正文。
3. 确认两次 `since`、`upper_us` 一致。按组逐桶相减，从小到大累加到窗口样本数的 95%，取对应的微秒上界。溢出桶记为大于 300 秒。重启、计数回退或无样本时跳过该窗口。阶段有重叠，不能相加或相减各阶段的 P95。

| 观察项 | 下一步判断 |
| --- | --- |
| `entry_to_body`、`body_to_dispatch`、`entry_to_dispatch` | 区分入站读取和网关收到正文后的处理。若读取慢，同步核对客户端上传与反向代理缓冲 |
| `token_estimate`、`pricing`、`reserve` | 定位计数、定价和预扣。小输入检测另算，首次在预扣前，准入时的检测计入 `admission` |
| `admission`、`capacity_waited`、`capacity_wait` | 同时看等待请求数和等待时长。等待时长只覆盖实际发生等待的请求 |
| `connection_new`、`connection_reused`、`upstream_upload`、`dispatch_to_first_event` | 判断建连、上传或上游输出等待是否偏高。结合渠道监控核对每个模型和渠道 |
| `redispatch`、`retry_dispatch_to_first_event` | 再次出站可能有多种原因。用上游状态码和重试原因单独统计 429 |
| `entry_to_client_data`、客户端首个可见文本 | 网关首次写出可能包含工具调用或本地回复。客户端分别记录首个有效事件、首个可见文本及工具调用开始时间 |

按[分段指标说明](docs/downstream/relay-reliability/README.md#中继分段耗时)分别查看 `responses`、`responses_ws`、`claude`。大小分组下界包含在内，约 1 MiB 的样本可能分落 `64k_1m` 和 `1m_4m`。接口没有模型、渠道或流式标签，需与同期业务统计对照。用 `total_alloc`、`num_gc` 的差值除以窗口秒数得到进程分配速率与 GC 频率，后台任务也会影响这两个值。

## 4. 实施方案

### 4.1 减少 Codex 分词的临时对象

- 从 [Token 计数入口](service/token_counter.go#L103)追到 [tokenkit.Count](tokenkit/tokenizer.go#L27)。本地分配采样的热点是对每个分词片段构造完整正则匹配对象。计数只需要片段边界和分词数量，优先评估依赖支持的轻量遍历方式或可由依赖上游接收的改进。保留原计数路径作为回退。
- 实验涉及分词器和正则库内部实现，不能直接上线。正式方案不得依赖私有字段或本机修改过的模块缓存。复用缓冲区时须隔离并发请求，避免长期保留大正文。
- 保持模型到编码的映射、分词规则和超长连续片段切分逻辑。保留 `CountToken`，不以粗估替换现有计数。跨请求前缀缓存暂缓，待验证分词边界、命中率和隔离成本后再评估。
- 实验仅核对了两种编码共 38 个样本。发布前用新旧完整计数路径对照空白、转义、混合语言、代码、长数字、超长连续文本、工具输入输出、临界长度和多轮追加。逐条比较输入计数、计价档位、预扣、结算、退款及上游缺失用量时的处理。

### 4.2 复用同一请求的小输入估算

普通 HTTP 请求可能在[预扣前](controller/relay.go#L205)和[渠道准入循环](controller/channel_concurrency.go#L161)重复检查。开启[渠道小输入响应](docs/downstream/channel-monitor/probe-policy.md)且输入符合检测条件时，前期基线中约 1 MiB 的 Codex 样本单次[完整上下文估算](service/channel_small_input_response.go#L48)约 85 ms、86.6 MiB。两次检查都需完整估算时，复用一次可省去其中一次的分词开销。

- 只在首次需要时计算。对同一份不可变输入、协议和原始模型，保存输入 Token 数、输出上限与适用性。请求内容改变或无法确认等价时重新估算，WebSocket 每次生成独立处理。
- 每次仍读取当前物理渠道策略，重新判定阈值、响应文本和是否允许本地回复。该估算包含 JSON 结构，不能直接复用计费 Token 数。功能关闭时仍可能查询策略，数据库读取优化另行评估。
- 回归检查阈值相等、切换渠道、等待期间策略变更、插件替换正文、多模态跳过、取消和已预扣后本地回复。验证每份相同输入只完整估算一次，本地回复零扣费且不占上游 RPM。

### 4.3 缩短上游等待与重试

1. 按模型、输入大小、渠道比较首字、TPS、成功率、缓存命中率和上游尝试数。单渠道接近限额时，先检查共享组和备用渠道余量，再把部分新会话分配给健康候选。
2. 检查[会话亲和](docs/downstream/channel-monitor/smart-scheduling.md#渠道亲和与故障接管)的规则命中。Codex 关注 `prompt_cache_key`，Claude 关注 `metadata.user_id`。保持健康会话原有绑定，区分新旧会话观察首字和缓存变化。
3. 若连续 429 占比较高、备用可用且允许跨渠道重试，在独立配置环境对照原值与原地重试 1 次。默认额外 3 次，每次间隔 1 秒，普通重试另计。[`smart_schedule_rate_limit_same_channel_retry_count`](docs/downstream/relay-reliability/README.md#重试范围) 对全部匹配策略全局生效。共享配置下无法按单个模型灰度。先核对所有受影响组，失败率上升时恢复原值。

### 4.4 进一步降低长请求内存与写出开销

| 候选改动 | 必须保留的行为 | 实施条件 |
| --- | --- | --- |
| [请求体读取](common/body_storage.go#L338)按已知长度进行有上限的预分配 | 不盲信长度。保留超限拒绝、短读、未知长度、解压后限制及磁盘回退语义 | 读取分配仍突出时做单独对照 |
| [Claude 透传](relay/claude_handler.go#L33)减少无用复制 | 验证模型映射、系统提示、推理参数、插件与最终出站字节一致，保留重试隔离 | 透传流量足够且性能采样确认复制热点 |
| [模型键检查](middleware/distributor.go#L391)跳过非键长字符串 | 保留 JSON 合法性、重复模型拒绝、转义和跨块处理 | 同时检查长短请求，字面量键直接比较，转义键仍解码 |
| [SSE 写出](relay/helper/common.go#L242)减少单事件内的复制 | 保留逐事件刷新、错误处理、超时、脱敏及取消行为 | 原生文本事件的独立采样显示写出约占 27% 的 CPU 样本，保留大帧与慢读回归 |

[重试快照](relay/common/relay_attempt.go#L179)已有响应写出后的释放逻辑。只在堆采样显示仍有大对象留存时继续追踪引用，不提前释放仍可重试的输入。

## 5. 压测、验收与回滚

**以下是建议的试验门槛，按首轮生产基线校准。** 每次只改变一个因素，分别保存原版和候选版的结果。

### 5.1 隔离环境压测

固定请求和模拟上游响应，保存可复跑的基准夹具。每组至少测三轮，比较耗时中位数、分配字节、分配次数和 CPU 采样。覆盖短输入、256 KiB、1 MiB 和实际高分位包体，HTTP 与 WebSocket 分开验证。

全链路压测使用与线上相同的资源限额、独立数据库和 Redis，覆盖鉴权、预扣、选路、转发、结算和监控。先复现两种协议各半的基线，再按生产流量比例复测。生产环境仅观察自然流量。

| 场景 | 流量与时长 | 重点观察 |
| --- | --- | --- |
| 逐级加压 | 200、300、500 RPM，每档预热后持续 15 分钟 | 记录业务请求数、上游尝试数和在途数，定位开始排队的负载 |
| 稳态 | 500 RPM 再持续 30 分钟，平均每条流 12 秒 | 约 100 并发，观察堆、RSS、GC、队列和数据库等待趋势 |
| 长流 | 保持 500 RPM，模拟平均 20 秒的流 | 理论在途约 167 条，验证上游变慢时的准入、等待和恢复。达到资源上限即停止加压 |
| 突发与故障 | 每 1.2 秒集中到达 10 条，另行注入慢读、取消、429 和上游中断 | 检查首帧长尾、重试次数、并发租约释放和账务一致性 |

### 5.2 放量条件

| 验收项 | 建议通过标准 |
| --- | --- |
| 计数与账务 | 同一输入与响应下结果逐条一致，无重复扣费、漏退、越限放行、串流、缺帧或输出后重复发起 |
| Codex 分词 | 同一 1 MiB 基准中，前置耗时至少下降 25%，累计分配至少下降 50%，短请求和 Claude 对照组无明显退化 |
| 小输入复用 | 关闭时不执行完整估算，开启时每份不变输入最多完整估算一次，策略变更立即生效 |
| 调度试验 | 同模型、包体和可比上游负载下，受影响组客户端首字 P95 或工具调用首帧 P95 改善，最终成功率和缓存命中率无明显下降 |
| 持续承载 | 目标档无持续排队、换页或监控积压，流量结束后在途计数回落。对照 CPU、RSS、分配速率、GC 频率及客户端 P50/P95 |

若改动 `tokenkit/`，在该目录以 `GOWORK=off` 运行 `go test ./...` 和 `go build ./...`，再跑根模块相关回归。若实现改变数据库行为，在真实 SQLite、MySQL、PostgreSQL 分别验证，涉及独立日志库时同步覆盖并记录版本、命令和结果。

### 5.3 发布与回滚

代码改动在支持独立分流时按 5% → 25% → 100% 放量，每档至少观察三个可比的 10 分钟窗口，样本不足时延长。单实例先在隔离副本验证，维护窗口排空在途请求再切换。全局调度设置单独试验并保存原值。

发现相同样本计数或账务不一致、跨请求数据混用、违规重放时，立即停止放量并回退。若连续两个可比窗口内最终失败率增加至少 0.5 个百分点、客户端首字 P95 恶化超过 10%，或资源占用持续上升且无法回落，停止试验并恢复原镜像或配置。回退后核对在途流、账务和监控积压，保留原有账务记录、去重状态和待处理事件。
