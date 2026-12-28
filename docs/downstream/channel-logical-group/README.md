# 渠道逻辑归组

逻辑归组让多个物理渠道共享智能调度和状态探测身份。逻辑组不是新的渠道、计费账户或普通监控展示维度。

## 共享和隔离

- 智能调度将同组物理候选合并为一个逻辑候选，样本和路由保护按逻辑组保存。
- 状态探测按逻辑目标去重，每轮选择一个物理成员执行。
- 成本、余额、倍率、普通性能、日志、审计和并发租约仍按物理渠道记录，不生成逻辑组汇总。

## 归组规则

管理员在渠道管理的“同渠道配置”入口创建逻辑组。成员必须非空、不能重复，一个物理渠道最多属于一个组；weight 默认 1，最大为 1,000,000，显式 0 表示不分配权重。

归组预检比较渠道基础地址的规范化结果：统一 scheme 和主机名大小写、折叠默认端口、清理末尾斜杠和片段、排序查询参数；账号密码和敏感参数不能用于归组。

## 管理接口

接口位于 `/api/channel/logical-groups`，查询和预检需要 ChannelRead，创建、替换成员和启停需要 ChannelWrite，删除需要 ChannelSensitiveWrite。成员替换、状态变更和删除使用 revision；旧 revision 返回 409。响应只返回脱敏成员信息，不返回渠道 Key。

- `GET /api/channel/logical-groups`
- `GET /api/channel/logical-groups/:id`
- `POST /api/channel/logical-groups/precheck`
- `POST /api/channel/logical-groups`
- `PUT /api/channel/logical-groups/:id/members`
- `PUT /api/channel/logical-groups/:id/status`
- `DELETE /api/channel/logical-groups/:id`

## 运行时行为

运行时使用包含 logical ID、revision、成员 ID、weight 和地址摘要的冻结快照。已经运行的调度和探测任务沿用启动时的关系快照；缓存刷新失败时不会发布半套关系。全局开关 `CHANNEL_LOGICAL_GROUP_ENABLED` 或单组 disabled 时，新请求回退到物理渠道路径，关系和历史保留。

组内选成员时先过滤禁用、冷却、模型不支持和并发不可用渠道，再按 weight 选择；并发仍调用物理渠道租约，不创建逻辑组租约。

对智能调度管理的分组和模型，会话绑定同时记录逻辑组和上次使用的物理渠道。成员移到其他组后，会话仍从原组当前可用的成员中按权重选择。旧绑定只有物理渠道编号，首次成功复用时补记当时的逻辑组，无法追溯升级前的归属。

严格亲和下，原组无可用成员时返回 HTTP 503。准入时满载则在组内重选，等待超时返回 HTTP 429。优先亲和允许按当前策略接管。关闭“成功改绑”后，同组成员仍能续期，其他组不能覆盖原绑定。显式固定物理渠道的请求始终遵循原有固定规则。

逻辑组降级后，计入样本的手动测试和定时探测都按组内共享状态推进恢复。同一探测结果重复上报只计一次。探测期间组成员发生调整时，旧修订的结果不会改变新修订的状态。试放期间遇到符合保护条件的业务失败，整组重新降级。

逻辑归组不自动建立[共享上游账户](../channel-monitor/upstream-accounts.md)或[共享限流组](../channel-monitor/shared-limits.md)。需要共用余额或额度时分别显式配置。
