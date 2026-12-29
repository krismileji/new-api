# 4 核 8 GB 服务器性能优化方案

2026 年 12 月 29 日的 [Codex 与 Claude Code 长上下文中继优化方案](LONG_CONTEXT_PERFORMANCE_PLAN.md) 单独列出分词、并发流和首字延迟的实测与验收方法。下文保留 12 月 21 日采样和当时的部署状态。

**日志查询、调度样本复用、同池刷新协调和数据库读写优化已在本地实现，尚未部署。** 继续使用现有 4 核 8 GB 服务器。线上指标均为改动发布前的采样，实际资源降幅待上线后观察。当前无需修改服务器参数。

日常流量约为 200～300 RPM。500 RPM 是后续在隔离环境中验证的容量目标，当前采样无法证明服务器已具备这个容量。

## 1. 线上基线

2026 年 12 月 21 日北京时间约 17:17～17:29，通过渠道监控、应用性能页、Linux 系统计数器、MySQL 性能统计、Redis 统计和近期应用日志只读采样。各指标采样时刻不同。

| 指标 | 观测结果 | 判断 |
| --- | --- | --- |
| 渠道 RPM / 并发 | 两次快照分别为 240 / 74、229 / 65 | RPM 按近 60 秒上游尝试计数，包含重试和探测 |
| CPU 空闲 / I/O 等待 | 30%～51% / 18%～34% | 优先排查磁盘等待 |
| 系统可用内存 / 已用交换空间 | 约 1.4～2.2 GiB / 1.8～1.9 GiB | 有换页活动，扩大数据库缓存前须核对内存峰值 |
| 磁盘 | 已用约 70%，可用约 23 GiB | 日志表文件约 13.8 GiB，需跟踪增长 |
| 应用内存 | 进程常驻内存约 1.7～2.8 GiB，Go 已分配内存曾从 1.2 GB 回落到 733 MB | 短时采样不足以判断内存泄漏 |
| Redis | 使用内存约 900 MB，两次瞬时输出约 9～29 MB/s | 需验证调度样本重复读取占比 |
| 监控消费 | 两次写入队列均为 0 / 8,192，处理延迟 1 秒、0 秒，累计丢弃均为 6 条 | 暂不扩大队列，持续关注新增丢弃和历史缺口 |

### 两段 MySQL 增量采样

| 指标 | 60 秒，日志表读取集中 | 45 秒，日志表读取很少 |
| --- | ---: | ---: |
| 事务提交次数 | 2,993 | 2,195 |
| 每秒事务提交次数 | 49.9 | 48.8 |
| 平均提交耗时 | 25.3 ms | 22.5 ms |
| 日志表读取行数 | 2,388,615 | 10 |
| 缓冲池等待空闲页次数 | 1,790 | 0 |
| 行锁等待次数 | 158 | 97 |
| 智能调度路由状态更新行数 | 1,370 | 1,030 |

两段采样的事务提交频率都接近每秒 50 次。日志查询集中时，缓冲池等待显著增加。日志读取很少时，提交耗时依然超过 20 ms。因此，日志查询和持续写入需要分别优化。表读取行数来自 MySQL 表级计数，不能直接换算为物理磁盘读取次数。

另有两项影响判断的因素。

- **监控重试。** 约 9 分钟内，今日事件处理重试从 10,591 增至 10,669。近期日志多次出现智能调度池刷新配置冲突。同一事件可重复计数，不能将其计为用户请求失败。
- **上游等待。** 渠道 6 承担约 80%～85% 的 RPM 和 89% 的并发，近 15 分钟首字约 11 秒。监控提示部分数据不完整。复测时应对齐上游、模型和并发，单独观察网关处理耗时。

### 校时后复查

北京时间 18:27:26～18:27:57，日志表读取 0 行，写入 77 行。MySQL 缓冲池等空闲页次数为 0，提交 1,198 次，平均 20.4 ms。同期路由状态表读取 76,915 行、更新 661 行，渠道倍率表读取 29,733 行，模型样本状态表读取 42,475 行。计数覆盖全实例各调用方，不能全部归因于局部调度。这个窗口仍有提交等待，暂不扩大缓冲池。

18:19～18:27 的近期应用日志中，9 条池级刷新冲突均显示物理路由的当前版本比计算时多 1。该结果能确认读写之间有其他更新，无法确定全部由哪条路径触发。日志按时间限频，不宜据此估算重试总数。

## 2. 第一阶段：减少重复读取和计算

### P0 · 普通日志翻页复用本次查询的统计

约 9 分半内记录了 27 条慢 SQL，其中 13 条来自用量汇总，平均耗时 1.88 秒，最长 4.04 秒。相关代码见[用量汇总](model/log_user_visible.go#L80)和[日志统计组件](web/src/features/usage-logs/components/common-logs-stats.tsx#L48)。

**本地已调整，尚未部署。** 使用日志、绘图日志和任务日志共用[最近 15 分钟的默认范围](web/src/features/usage-logs/lib/utils.ts#L88)。未手选时间时，点击搜索或重置会重新取最近 15 分钟。使用日志的额度统计和导出默认跟随列表，需要当天累计额度时选“今天”。上线前可以手动缩短查询区间。

| 操作 | 调整前 | 本地调整后 |
| --- | --- | --- |
| 首次查询、主动搜索、重置 | 查询明细、总数和统计，重新搜索可能同时触发旧条件请求 | 按最终条件取明细、精确总数、区间额度及近 60 秒 RPM、TPM |
| 同次查询翻页、调整每页条数 | 再次计数，页码变化还可能触发额外统计请求 | 重新取明细，复用已有总数、额度、RPM 和 TPM。要看新的速率，点击搜索 |
| 直接打开后续页、切换用户或视图、没有已知总数 | 计算精确总数 | 仍计算精确总数。仅有同一用户、权限和筛选范围的已知总数时才向普通日志列表传 `skip_total=1` |

[列表接口](model/log.go#L657)接收 `skip_total=1` 时跳过 COUNT，返回 `total=-1` 表示未重新统计。未传该参数时仍返回精确总数。前端使用本次查询取得的总数，旧服务端直接返回的精确值也可正常展示。绘图和任务日志只调整了默认查询时间和搜索刷新方式。

本次优化保留精确统计。手动选“今天”时，`SUM(quota)` 仍需累加所有匹配值，[现有时间和类型索引](model/log.go#L60)没有包含 `quota`，取值还可能需要访问数据行。

线上已观察到额度汇总耗时较高，未取得具体慢查询的执行计划，不能断言缺索引或最新一页查询也慢。在隔离副本上用相同筛选条件分别检查明细、总数、额度的普通 `EXPLAIN` 和实际耗时，核对选中索引、预计读取行数、是否需要额外排序与回表。先量化收益再考虑增加索引，避免加重日志写入。参考 [MySQL 索引使用](https://dev.mysql.com/doc/refman/8.4/en/mysql-indexes.html)和 [LIMIT 优化](https://dev.mysql.com/doc/refman/8.4/en/limit-optimization.html)。

### P0 · 智能调度每轮读取最新样本

[完整调度](controller/channel_ratio_monitor_schedule_route.go#L375)原本已经一次读取、分窗口计算。此次修改了事件触发和排队执行的[池级局部刷新](controller/channel_ratio_monitor_schedule_runtime.go#L1042)。过去自适应、性能和稳定性三个指标分别读取同一渠道模型的[样本窗口](service/channel_monitor_redis_route_health.go#L540)，现在三项指标共用一次读取，独立故障判断仍走原逻辑。

- 每轮池级刷新开始时，按物理渠道和模型读取当时 Redis 已处理的最新样本。同一轮内读一次、算三次，下一轮立即重读，不设跨轮缓存时间。
- 成功率和稳定性需要完整窗口。保留[本轮事件序号上限](controller/channel_ratio_monitor_schedule_redis_runtime.go#L211)，按各指标的观察起点、窗口、有效性和样本上限筛选。逻辑渠道的事件刷新先按成员限量再合并，后台排队刷新先合并再限量，保留了各自原有的计算顺序。
- 分别记录每次刷新读取次数、返回字节、Go 内存分配量和耗时，对同一组事件比较评分、路由、冷却和故障切换结果。Redis 全实例的瞬时输出无法证明这条路径占用了多少服务器资源。

### P1 · 渠道监控展示

沿用[渠道监控 Redis 增量统计与恢复设计](CHANNEL_MONITOR_REDIS_READ_AUDIT.md)。手动刷新取最新的增量统计和同版本快照。缺失时合并同一范围的初始化与回源，保留来源、截止时间和完整性提示。事件消费有延迟时，明确显示统计截止时间。调度决策、并发准入与实际记账不使用页面缓存。

## 3. 第二阶段：减少调度读写和冲突重试

| 调整项 | 调整前 | 本地调整后 | 影响与限制 |
| --- | --- | --- | --- |
| [同池局部刷新](controller/channel_ratio_monitor_schedule_runtime_throttle.go) | Redis 事件和后台队列可同时按同一旧版本计算，写回时其中一方可能重试 | 同进程的同一数据库、分组和模型依次刷新，等待后重新读库、取样。取消等待不推进事件序号 | 减少重叠计算造成的冲突。同池等待可能增加，其他池仍可并行计算。跨实例、完整调度和手动修改继续做版本校验 |
| [倍率和成本读取](model/channel_monitor_economic_revision.go) | 每个局部池都取全量监控记录 | 只查参与本次计算的渠道，逻辑渠道沿用原代表成员 | 减少传输和内存分配。保留全局经济版本、分组倍率锁和完整调度的全量读取 |
| [模型样本读取](model/channel_smart_schedule_route.go#L498) | 查询完整历史样本，包括大段样本 JSON | 仅取渠道、模型和观察起点，实时样本仍由 Redis 提供 | 局部刷新无需加载旧样本，保留重置边界和管理页原有明细 |
| [普通自适应写回](model/channel_smart_schedule_route.go#L2342) | 活跃物理路由整行回写，包括评分明细 | 只更新 19 个相关字段，保留零值、清空分数和修订号 | 缩小单条 SQL。仅时间变化的路由仍批量写，完整调度、逻辑路由和试放恢复走原流程 |

用相同 SQLite 测试数据对比写回前后，在 `TestSmartScheduleRoutingDatabaseMatrix/sqlite` 中临时开启 SQL 记录。每组均执行 5 条 UPDATE，其中 4 条普通更新的字段数从 48 降到 19，另 1 条批量更新仍为 2 列。该结果只验证语句范围，无法推算磁盘写入量、事务数量或整机资源降幅。

**保留原有时间戳和修订号。** 全部渠道降级时，滚动评分的有效期依赖更新时间。推迟 5～10 秒写入可能影响兜底选择和旧快照校验，因此本次不做延迟合并。立即摘除、冷却和账务处理不经过新增的局部刷新等待。

## 4. 第三阶段：按复测结果调整现有服务器

### 内存预算

以下是 8 GiB 的规划参考，包含进程额外开销，不直接作为容器硬限制。

| 用途 | 预算 |
| --- | ---: |
| new-api | 3 GiB |
| MySQL 整体 | 1.5 GiB |
| Redis | 1.2 GiB |
| Docker、面板、Nginx 等 | 1 GiB |
| 操作系统及可用缓冲空间 | 1.3 GiB |

### 4.1 先做只读检查

**目前建议只执行本节。** 下面按上次看到的宝塔终端和 Docker 容器名编写。线上为 MySQL 8.2.0，命令参考 MySQL 8.0 和 8.4 官方文档，尚未在这台机器上执行调参。以下代码块需按所在终端和执行条件分开使用。

在宝塔的本地服务器终端执行以下 Linux 命令。确认数据库容器仍为 `new-api-mysql`。若名字或部署方式已变，先核对实际服务。

```bash
docker ps --format '{{.Names}}  {{.Image}}  {{.Status}}'
docker stats --no-stream new-api new-api-mysql new-api-redis
free -m
vmstat -w 2 6
cat /proc/pressure/io /proc/pressure/memory
```

看 `free` 的 `available`、`vmstat` 第 2 行采样起的 `si/so`（换入换出）和 `wa`（I/O 等待）。交换空间已有占用时，重点看当前是否持续换页。已有内存压力或容器空间不足时先不扩容。

在终端把 `DB_ADMIN` 换成已有的 MySQL 运维账号，按提示输入密码。也可以用已连接该实例的数据库管理工具执行后面的 SQL。

```bash
docker exec -it new-api-mysql mysql --protocol=socket -u DB_ADMIN -p
```

进入 `mysql>` 后记录原值和持久化状态。最后一条查询无结果表示该变量没有单独的持久化记录。

```sql
SELECT VERSION(), @@global.innodb_buffer_pool_size AS original_bytes,
       @@global.innodb_buffer_pool_chunk_size * @@global.innodb_buffer_pool_instances AS step_bytes,
       @@global.persisted_globals_load AS load_persisted;
SHOW GLOBAL STATUS LIKE 'Innodb_buffer_pool_resize_status%';
SELECT VARIABLE_NAME, VARIABLE_VALUE
FROM performance_schema.persisted_variables
WHERE VARIABLE_NAME = 'innodb_buffer_pool_size';
```

在相似自然流量下，将下列查询间隔 60 秒执行两次。分别选取有日常日志查询和没有大范围查询的时间段，不额外制造请求。

```sql
SHOW GLOBAL STATUS WHERE Variable_name IN
  ('Uptime', 'Innodb_buffer_pool_wait_free', 'Innodb_buffer_pool_reads',
   'Innodb_buffer_pool_read_requests', 'Innodb_row_lock_waits', 'Innodb_row_lock_time');
SELECT OBJECT_SCHEMA, OBJECT_NAME, COUNT_FETCH, COUNT_UPDATE
FROM performance_schema.table_io_waits_summary_by_table
WHERE OBJECT_NAME IN ('logs', 'channel_smart_schedule_route_states');
SELECT COUNT_STAR, SUM_TIMER_WAIT
FROM performance_schema.events_statements_summary_global_by_event_name
WHERE EVENT_NAME = 'statement/sql/commit';
```

取后一次减前一次的增量。平均提交耗时（毫秒）为 `ΔSUM_TIMER_WAIT / ΔCOUNT_STAR / 1,000,000,000`。没有提交、计数器重置或实例重启时跳过该窗口。

| 复测结果 | 处理 |
| --- | --- |
| 日志读取集中时才出现大量 `wait_free` | 先缩小日志范围、按需统计，保持 256 MiB |
| 多个可比窗口仍频繁出现 `wait_free`，主机及容器均有余量 | 隔离环境先试 512 MiB，再考虑维护窗口 |
| `wait_free` 接近零，提交仍慢 | 重点核查小事务数量、刷盘等待和行锁，不继续加缓冲池 |

### 4.2 有维护窗口才试调 MySQL

**动态扩缩无需重启 MySQL，但可能让新事务等待。** 有持续请求且不能容忍短暂停顿时，停在 4.1。先在同版本隔离环境演练扩容与回退。线上执行前确认可用备份、无长事务、当前无调整任务，避开备份和高峰。参考 [MySQL 8.0 缓冲池调整](https://dev.mysql.com/doc/refman/8.0/en/innodb-buffer-pool-resize.html)与 [8.4 调整进度说明](https://dev.mysql.com/doc/refman/8.4/en/innodb-buffer-pool-resize.html)。

**试调前核对。** 仅在原值为 268435456（256 MiB）、目标值 536870912（512 MiB）是 `step_bytes` 整数倍、调整状态码为 0 时采用下例。检查在途事务，长事务未结束时推迟，不强制终止。

```sql
SELECT COUNT(*) AS active_trx, MIN(trx_started) AS oldest_start
FROM information_schema.innodb_trx;
```

**临时调整。** 在 `mysql>` 单独执行一次，不写入重启配置。

```sql
SET GLOBAL innodb_buffer_pool_size = 536870912;
```

**检查是否完成。** 只重复查询状态。状态码回到 0、状态文字无失败且实际值为 536870912 后，再按 4.1 复测。调整中不要叠加第二次调整。

```sql
SHOW GLOBAL STATUS LIKE 'Innodb_buffer_pool_resize_status%';
SELECT @@global.innodb_buffer_pool_size AS current_bytes;
```

**保留或回退。** 比较多个相似高峰窗口的等待次数、提交延迟、可用内存、换页和请求错误率。若无明显收益或出现回退，待调整结束并具备同样的维护条件后，恢复记录的原值。下面的回退命令只适用于原值为 256 MiB 的情况，执行后再次查询状态。

```sql
SET GLOBAL innodb_buffer_pool_size = 268435456;
```

只有确定保留 512 MiB 时才处理持久化。优先修改实际部署中管理该参数的原配置，保留原件。若已采用 MySQL 持久化变量、`load_persisted=1` 且数据目录持久挂载，可选用下面的方式，避免多处配置冲突。执行后复查 4.1 的持久化记录，无需为验证专门重启生产库。

```sql
SET PERSIST_ONLY innodb_buffer_pool_size = 536870912;
```

回退时还要恢复原启动配置。若原先无持久化记录，且本次新增了该记录，使用 `RESET PERSIST IF EXISTS innodb_buffer_pool_size;`。若原先有值，用 `SET PERSIST_ONLY` 写回原持久化值。持久化操作与当前运行值分开处理。参考 [MySQL 持久化变量](https://dev.mysql.com/doc/refman/8.4/en/persisted-system-variables.html)。

### 4.3 其他参数暂时保持

- **MySQL** 保持 `innodb_flush_log_at_trx_commit=1`、`sync_binlog=1`、连接上限 500 和 72 小时 binlog 保留期。暂不升到 1 GiB。
- **Go** 仅在应用常驻内存峰值与持续换页同时出现时，另开一次试验。先在隔离环境的应用服务环境变量中新增 `GOMEMLIMIT=3GiB`，保留现有 `GOGC`。该值是[运行时软限制](https://go.dev/doc/gc-guide)，进程常驻内存可能更高。对比 GC、CPU、错误率和请求延迟。暂不启用请求体磁盘缓存。
- **应用部署** 先确认线上实际部署方式、应用服务名、配置文件和镜像版本。若由 Compose 管理，备份原配置并确认可恢复原镜像。在部署目录修改应用服务环境变量，使用 `docker compose config --services` 核对服务名。仅在已切走流量或维护窗口内等待在途流式请求结束后，替换命令中的 `APP_SERVICE` 并执行 `docker compose up -d --no-deps --no-build --pull never APP_SERVICE`。检查服务健康、模型请求和监控消费。回退时恢复原配置及镜像，再按同样流程更新应用。单实例[重建容器](https://docs.docker.com/reference/cli/docker/compose/up/)会中断服务，无法接受中断时不要执行。
- **Redis 与磁盘** 保留淘汰策略和去重保留时间，按日跟踪日志表、binlog 和剩余容量。归档前先核实审计、对账和恢复需求，不清库、不删日志。

## 5. 验收与回滚

先在隔离环境用相同流量样本对照，覆盖日志集中查询和普通转发两种场景。每次只发布一项可独立回退的改动。生产环境仅观察自然流量，在相近 RPM、并发、模型、请求体大小和上游延迟下比较多个高峰窗口。

| 指标 | 建议验收目标 |
| --- | --- |
| CPU I/O 等待 | 高峰可比窗口平均低于 10% |
| MySQL 平均提交耗时 | 低于 15 ms |
| 最新日志 | 在浏览器与服务器时钟同步的前提下，搜索返回所选范围内最新可见数据。已有统计时翻页跳过重复计数和额度查询 |
| Redis 调度样本 | 在同一轮池级刷新内，同一物理渠道和模型的三次样本读取合为一次。核对实际流量、分配量和耗时变化 |
| 智能调度 | 对比每千次上游尝试的冲突重试、调度写入量和消费延迟。单独记录更新行数、事务数和平均提交耗时 |
| 内存与换页 | 可用内存稳定在 1.5 GiB 以上，无持续大量换入换出 |
| 业务正确性 | 无新增监控丢弃，计费和权限结果一致，故障切换与请求成功率无退化 |

这些数值是试验目标，尚未验证。影响数据库行为的代码改动须在真实 SQLite、MySQL、PostgreSQL 上验证，涉及独立日志库时同步覆盖相应路径。

若出现统计越权、计费差异、漏记、调度切换延迟或新增丢弃，立即停止发布并回退本阶段改动。若高峰期换页、GC、请求延迟或数据库等待持续恶化，恢复上一版参数并复测。回滚保留账务事实、待处理事件和去重记录，不通过清空 Redis 或删除日志恢复服务。

## 6. 本地验证记录

本轮数据库测试使用独立临时实例。SQLite 3.50.4、MySQL 8.4.13、PostgreSQL 17.12 为主库测试版本，ClickHouse 26.8.71.3 仅用于独立日志库。调度优化另在本地 Docker 上使用与线上相同版本的 MySQL 8.2.0 复测。生产库未参与测试。本轮没有更改表结构、索引或数据库参数。

| 命令 | 结果 |
| --- | --- |
| `go test -count=1 -v ./controller -run '^TestLogExportDatabaseMatrix$'` | 四库均通过。全部、用户侧和仅自己三种列表的分页明细相同，显式跳过计数时返回 -1。导出、统计和数据库故障处理通过 |
| `go test -count=1 -v ./model -run '^TestLogQueriesHydrateChannelNames$'` | 三种主库均通过，覆盖主库与日志库分离、缓存开关及渠道名称可见性 |
| `go test -count=1 -v ./controller -run '^TestRedisAdaptiveRefreshConfigurationConflictDatabaseMatrix$'` | 三种主库均通过，覆盖倍率查询范围、观察起点、取消、旧版本冲突、重放和后续恢复 |
| `go test -count=1 ./controller ./model -run 'Log\|Schedule\|Adaptive\|RedisRuntime\|RuntimeRefresh'` | 本地定向回归通过。外部数据库分支由上面三组单独验证 |
| `go build ./...` | 根模块构建通过 |
| 在 `web/` 执行 `bun run test src/features/usage-logs`、`bun check -b`、`bun run build` | 30 个文件共 486 项测试、类型检查和生产构建通过 |
| 在 `web/` 对改动的 12 个前端文件执行 oxlint 和 oxfmt 检查 | 通过。全量 `bun run lint` 仍有未改动文件的既有错误，包括 `src/lib/utils.ts` 和公共表格组件 |

复跑外部数据库分支需使用隔离测试库。接口测试使用 `AUDIT_MYSQL_DSN`、`AUDIT_POSTGRES_DSN`、`AUDIT_CLICKHOUSE_DSN`。独立日志库测试使用 `TEST_MYSQL_DSN`、`TEST_MYSQL_LOG_DSN`、`TEST_POSTGRES_DSN`、`TEST_POSTGRES_LOG_DSN`。调度测试使用 `MONITOR_CONFLICT_MYSQL_DSN` 和 `MONITOR_CONFLICT_POSTGRES_DSN`。不要指向线上数据库。

### 调度优化补充验证

以下命令中涉及外部数据库的测试使用独立临时库，配置 `SCHEDULE_FIX_*`、`SCHEDULE_SNAPSHOT_*`、`IMMEDIATE_EJECTION_*` 下的 `MYSQL_DSN` 和 `POSTGRES_DSN`。Redis 使用 Docker 临时实例，端口仅绑定本机。

```powershell
go test -count=1 -v ./model -run '^Test(SmartScheduleRoutingDatabaseMatrix|ChannelSmartScheduleMonitorPublishedRoutesApplyWithGuards|ChannelSmartScheduleMonitorObservationBoundaries|ChannelSmartScheduleRecoveryConflictRollsBackWholePool|ChannelSmartScheduleRedisSnapshot.*|SmartScheduleTrafficWindowSurvivesRedisSnapshotReload)$'
go test -count=1 -v ./model -run '^Test(ChannelSmartScheduleDegradedFallbackDatabaseMatrix|SmartSchedulePermanentDurationDatabaseMatrix|ChannelModifierRoutingDatabaseMatrix)$'
go test -count=1 -v ./controller -run '^TestChannelSmartScheduleImmediateEjectionDatabaseMatrix$'
go test -count=1 -v ./controller -run '^TestRedisAdaptiveRefreshConfigurationConflictDatabaseMatrix$'
go test -count=1 ./controller -run '^TestAdaptiveRefreshWaitsOnlyForTheSamePoolAndHonorsCancellation$' -timeout 25s
go test -count=1 ./service -run 'ChannelSmartSchedule|ChannelMonitorRedis|ChannelMonitorRuntime'
go test -count=1 -v ./model -run '^TestChannelSmartSchedulePublishedRouteGuardsWithRealRedis$'
go test -count=1 -v "-overlay=$overlay" ./controller -run '^TestAdaptiveRefreshUsesIndependentWindowsAndReadsNewSamplesNextRound$'
go test -count=1 -v ./service -run '^TestChannelMonitor(TrafficRedisCompatibility|RedisRouteHealthDashboardWindowBudgets)$'
```

- SQLite 3.50.4、MySQL 8.4.13 和 PostgreSQL 17.12 的矩阵均通过。覆盖普通刷新字段写入和清空、静默批量更新、过期版本拒绝、立即摘除、降级托底、观察边界和整池回滚。同池互斥、不同池可同时计算、等待取消和后继刷新测试通过。
- Redis 8.8.0 通过路由发布保护、实时窗口、重复事件、采样上限和异常读取检查。真实 Redis 地址由 `SCHEDULE_RETRY_REDIS_ADDR`、`SCHEDULE_FIX_REDIS_ADDR`、`TEST_REDIS_ADDR` 提供。上面的 `$overlay` 是临时 Go 测试映射，仅将控制器测试夹具的 Redis 地址替换为隔离容器地址，验证下一轮重新读取新样本。
- `go test -count=1 ./controller ./model ./service -run 'Log|Schedule|Adaptive|RedisRuntime|RuntimeRefresh|ChannelMonitorEconomic|ChannelMonitorRedisConsumer'` 中，前两包通过。service 的 12 项插件登录与定时任务测试失败。以 `go test -overlay` 将本次修改的 Go 文件映射回 HEAD，复跑同一 service 筛选范围，失败的 12 项一致。调度和 Redis 专项通过。

将 MySQL 测试库改为 Docker MySQL 8.2.0，保持 SQLite 3.50.4 和 PostgreSQL 17.12，以下两组均通过，未跳过数据库分支。

```powershell
go test -count=1 -v ./model -run '^Test(SmartScheduleRoutingDatabaseMatrix|ChannelSmartScheduleMonitorPublishedRoutesApplyWithGuards|ChannelSmartScheduleMonitorObservationBoundaries|ChannelSmartScheduleRecoveryConflictRollsBackWholePool|ChannelSmartScheduleRedisSnapshot.*|SmartScheduleTrafficWindowSurvivesRedisSnapshotReload|ChannelSmartScheduleDegradedFallbackDatabaseMatrix|SmartSchedulePermanentDurationDatabaseMatrix|ChannelModifierRoutingDatabaseMatrix)$'
go test -count=1 -v ./controller -run '^Test(ChannelSmartScheduleImmediateEjectionDatabaseMatrix|RedisAdaptiveRefreshConfigurationConflictDatabaseMatrix)$'
```

两组控制器测试在同一进程内运行时，SQLite 即时摘除测试期间出现过一条 `no such table: system_tasks` 日志。该测试的临时表清单不含此表，未确认触发方。按上方的单独命令分别复跑，两组均在三种数据库上通过，未再出现该日志。

### 上游文件改动范围

- `controller/log.go`、`model/log.go` 和 `controller/log_export_test.go` 负责接收可选的计数参数、跳过重复计数及验证新旧客户端的返回契约。下游用户侧视图复用相同筛选条件。
- `web/src/features/usage-logs/` 下的 `lib/utils.ts`、`types.ts`、`index.tsx` 和 `components/usage-logs-provider.tsx` 统一默认时间范围与查询标识。
- 同一功能目录下的 `components/common-logs-filter-bar.tsx`、`components/task-logs-filter-bar.tsx`、`components/usage-logs-table.tsx`、`components/common-logs-stats.tsx`、`components/dialogs/export-logs-dialog.tsx` 和 `components/__tests__/mobile-filter.test.tsx` 让列表、统计、搜索、导出与翻页使用同一查询范围并验证交互。沿用现有时间选择器和分页组件。
