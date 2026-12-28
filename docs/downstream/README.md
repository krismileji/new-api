# 下游功能文档

本目录介绍 new-api 下游分支的功能与用法。上游项目为 QuantumNous/new-api，通用功能参阅项目 README 和官方文档。

## 从这里开始

- [使用指南](integration-guide.md)：功能依赖、启用顺序、多实例限制和关闭后的行为。
- [配置参考](configuration-reference.md)列出环境变量、Option、配置入口与默认值，以及 Compose 的 Redis 连接池和监控消费者配置。

渠道监控、请求内容采集和利润报表使用超级管理员面板会话。普通用户可使用已启用的分组监控和商城充值。管理员批量启用、停用或删除账号时，需要为本次操作和选中的整组用户完成一次二次验证。更改操作或目标后需重新验证。

## 功能目录

| 功能 | 内容 |
| --- | --- |
| [API 密钥排序与并发](integration-guide.md#api-密钥排序与并发) | 全量字段排序、持久化拖拽排序、当前请求并发与手动刷新 |
| [渠道监控](channel-monitor/README.md) | 上游同步与账户、自动任务、变量、余额预估、成本、利润与分析、智能调度与失败样本、探测和共享限流 |
| [逻辑归组](channel-logical-group/README.md) | 物理渠道共享调度、探测与降级恢复状态，组内仅剩一个成员时仍保留会话和故障接管能力 |
| [使用日志](usage-logs/README.md) | 最近 15 分钟的默认查询、翻页复用统计、用户侧预览、管理员诊断范围、脱敏和费用来源展示 |
| [中继可靠性](relay-reliability/README.md) | 中继分段耗时、失败切换、渠道监控中的零用量重试开关与优先流式输出、快速失败重试、429 原渠道原 Key 重试与次数耗尽后的冷却、错误中的上游域名脱敏、响应模型诊断和响应头超时 |
| [管理员分组访问](admin-group-access/README.md) | 管理员可用分组及模型广场的权限过滤 |
| [分组说明保留](group-pricing-descriptions.md) | 保留分组说明，并在分组监控中展示 |
| [图像生成定价保护](image-pricing-guard/README.md) | 原始模型未配置图像倍率时的请求保护，包含图片任务插件入口 |
| [非流式请求渠道限制](configuration-reference.md#非流式请求渠道限制) | 设置仅接受流式请求的渠道，以及非流式请求被拒绝时的提示 |
| [Codex 联网搜索](configuration-reference.md#codex-联网搜索) | 独立搜索的渠道筛选规则及不支持搜索时的提示 |
