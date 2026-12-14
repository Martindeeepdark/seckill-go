# 秒杀任务监控与 Jaeger 联调

## 日志关联与上报开关

默认构建包含 OpenTelemetry。应用和领域代码只传递 context，业务日志使用 InfoContext、WarnContext 或 commonlogs.CtxInfof。跨 goroutine 保留关联信息，取消和超时由工作协程控制。不要把 HTTP 请求或 W3C 头放进订单事件。

| 方式 | 日志关联 | 上报 |
| --- | --- | --- |
| 默认构建，SECKILL_TRACE_ENABLED=false | 本地 SDK 生成上下文，跨服务保持同一 traceId | 不创建导出器 |
| 默认构建，SECKILL_TRACE_ENABLED=true | 同上 | 发送至 SECKILL_TRACE_ENDPOINT |
| OTEL_SDK_DISABLED=true 或构建时加 -tags nootel | 保留关联 ID，透传已有的 W3C v00 父节点 | 不创建 SDK 或导出器 |

SECKILL_TRACE_ENABLED 覆盖 YAML 的 trace.enabled。OTEL_TRACES_EXPORTER=none 禁止导出。SDK 和导出器在进程启动时配置，修改后重启。无 SDK 构建示例为 `GOFLAGS=-tags=nootel bash scripts/docker-build.sh`。可选模块仍列在 go.mod 中，运行 `bash scripts/check-tracing.sh` 验证编译依赖。

**查日志**时取抢购响应头 X-Trace-Id 或响应体 requestTraceId，按 JSON 字段 traceId 搜索网关、处理器及下游服务。成功的 gRPC 方法日志为 debug，失败时为 warn。只记录方法名和状态码。分布式日志关联在关闭导出时仍可使用，Jaeger 中只会有已采样并上报的链路。

**查订单**时用 data.token，轮询接口仍接收字段 traceId。旧消息的 traceId 和订单表 trace_id 沿用原字段名，表示业务凭证。日志对应字段为 queueToken。同一分布式链路可以发起多次抢购，每次独立生成凭证。重投同一条队列消息沿用原凭证。重复发送 X-Trace-Id 不再实现 HTTP 去重。

## 在开发环境运行

使用 Go 1.25+、Docker Compose v2、OpenSSL、curl 和 Bash。从仓库根目录执行。构建按各服务的 go.mod 和 go.sum 拉取依赖，无需本地 go-common。这里用单个处理器暴露面板，多实例时只给一个实例映射管理端口。

```bash
export JOB_DASHBOARD_TOKEN="$(openssl rand -hex 24)"
export SECKILL_CLOSE_ORDER_DELAY=30s
export COMPOSE_FILE=docker-compose.yml:docker-compose.jaeger.yml
make docker-build
docker compose up -d postgres redis nats etcd jaeger
make migrate
docker compose up -d activity-service stock-service risk-service order-service support-service seckill-gateway seckill-processor seckill-job
REDIS_PORT=16379 bash scripts/smoke-setup.sh
```

只在隔离环境运行 smoke-setup，它会写入演示活动并将测试 SKU 的 Redis 库存设为 10000。已有订单库需要执行 007 迁移，去除与 PostgreSQL 原生 HASH 路由冲突的取模检查。它不搬移行，不自动回滚。上线前另行安排 DDL 窗口。

打开 [任务面板](http://127.0.0.1:8090)，输入本终端生成的 JOB_DASHBOARD_TOKEN。令牌仅留在页面内存，退出或刷新后重新输入。也可从终端检查状态。

```bash
curl -fsS -H "Authorization: Bearer $JOB_DASHBOARD_TOKEN" http://127.0.0.1:8090/api/overview
curl -i -fsS -H 'X-User-Id: 30010' -H 'Content-Type: application/json' \
  -d '{"activityNo":"1001","skuNo":"SKU001","quantity":1,"machineToken":"smoke"}' \
  http://127.0.0.1:8080/api/seckill/part-in
```

1. 保存响应顶层的 requestTraceId，在 [Jaeger](http://127.0.0.1:16686) 搜索这个 Trace ID。异步执行结束后刷新一次。正常情况下可以看到网关、NATS、处理器、下游 gRPC、超时关单和库存回补。定时任务各自创建根 span，在 seckill-job 下查询。
2. 在支付窗口内点「暂停关单」。超过到期时间后，该任务仍显示等待，执行次数为 0。点「恢复关单」，可用完整订单号查询结果，点击 Trace ID 查看同一条链路。
3. 仅在隔离环境演练重试。暂停后用新用户创建一笔订单，确认任务已入队，停止 order-service，再恢复关单。临时错误用尽 3 次执行机会后显示失败。恢复订单服务，待服务发现和健康检查恢复，点一次「重试」。重放沿用原始订单号、到期时间和生产者 traceparent。确认订单已关闭、库存只回补一次。
4. 结束后运行 `docker compose down`。开发用 Jaeger 使用内存存储，重启后历史链路会消失。

## 业务边界与配置

业务层只传递事实，启动代码绑定策略和适配器。

```go
err := app.jobs.Dispatch(ctx, PaymentTimeoutJob{OrderNo: created.OrderNo, CreatedAt: created.CreatedAt})
```

[处理器配置](../services/seckill-processor/configs/config.docker.yaml) 的默认值如下。

```yaml
jobs:
  close_order:
    queue: seckill.payment.timeout
    delay: 10m
    timeout: 20s
    max_attempts: 3
    backoff: [1s, 5s]
    concurrency: 4
```

- delay 从订单创建时起算，已投递的消息保留原始 DueAt。旧版 processor.payment_timeout_delay 和 NATS 的支付主题、重试间隔仍可作为缺省值。修改队列名需要先规划 JetStream durable 的迁移并排空旧消息。
- 建议用 SECKILL_CLOSE_ORDER_DELAY 同时覆盖处理器和定时服务的支付时长。仅使用 YAML 时，在两个服务中设置相同的 jobs.close_order.delay。[定时服务](../services/seckill-job/configs/config.docker.yaml) 另加 job.timeout_order_grace，默认 5 分钟。它只对已结束活动的超时订单做兜底。缩短时长前要确认旧的支付窗口已结束。
- max_attempts 包含首次执行。提前到达、暂停和重复投递不会消耗次数。退避按列表取值，超出长度沿用最后一项。timeout 通过 context 传播，处理函数必须响应取消。每个处理器实例独立应用 concurrency。
- NATS 模式的关单执行依赖 Redis 租约。业务操作必须幂等。发布、业务落库和记账之间没有分布式事务。Redis 账本异常时消费方要求重投，发布结果记账和定时任务观测是尽力而为。单主 Redis 需持久化并预留容量，避免驱逐。环境之间隔离 Redis 库，任务键前缀为 seckill:jobs:v1。
- 受限运行环境可为发号进程指定 SNOWFLAKE_MACHINE_ID，每个实例使用不同的 0 到 65535 整数。未指定时由 Sonyflake 检测私网地址。

## 面板读数与权限

面板只在设置至少 16 字符的 JOB_DASHBOARD_TOKEN 后启动，需要 NATS 和 Redis。JOB_DASHBOARD_ADDR 默认 127.0.0.1:8090。开发 Compose 只将管理和 Jaeger 端口映射到宿主机回环地址。JAEGER_UI_URL 应指向浏览器可访问的 Jaeger 地址。跨机器访问时使用受保护的内网、TLS 和身份网关。持有令牌的操作者共享读写权限，审计记录来源地址。

- 「任务记录」保留终态约 24 小时，按状态分页，每页 100 条。手动重试更新同一条记录。任务列表按过期时间倒序，延迟记录可能排在前面。
- 成功率、近一分钟完成数与耗时 P99 基于最近 500 条终态中的成功和失败，包含定时任务。跳过不参与统计。高吞吐时近一分钟完成数受样本数限制。失败重放后，历史失败仍计入样本。
- 「队列」展示秒杀、支付后处理、关单三个消费者的 JetStream 深度。待确认包含延迟消息。暂停和重放仅作用于关单队列。已执行中的任务和独立定时补偿会继续。永久业务失败、定时任务和其他主题没有重放入口。
- 十个定时任务由常驻 seckill-job 进程的 ticker 驱动。保持单副本，避免重复执行。缓存写入依赖未接入时预热及刷新标记为 skipped。Worker 每 10 秒上报，45 秒没有心跳视为离线。
- 面板每 5 秒刷新，提示无人消费、任务超期、失败、暂停或无法读取队列深度。当前仅提供页面提醒。最近 20 条操作可查，Redis 中最多保留 500 条操作请求。告警外发、个人账号权限和长期报表需另接平台。
