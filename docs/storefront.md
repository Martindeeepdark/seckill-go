# 拾刻 · 秒杀商城联调

## 本机体验

在仓库根目录使用 Bash、Go 1.25+、Docker Compose v2.24.4+（支持 !override）、OpenSSL 和 curl。需留出 8080 和 8025 端口。

```bash
bash scripts/store-up.sh
```

1. 打开 [商城](http://127.0.0.1:8080/)，使用这个精确地址，避免 Origin 校验失败。选择抢购，输入 demo@example.test。
2. 到 [Mailpit 收件箱](http://127.0.0.1:8025/) 查看六位码。所有测试邮件留在本机，任意能访问收件箱的人都能看到验证码。请勿转发端口。
3. 登录后等待异步下单，确认使用虚拟余额支付。在“我的订单”查看结果。每个新账号有 1000 元测试余额，按订单实际金额扣减，不支持充值、提现或真实履约。
4. 用 `bash scripts/store-up.sh down` 停止。独立项目 seckill-store 的 PostgreSQL 命名卷保留，Redis 和消息队列按临时环境处理。不要用此配置保存业务数据。启动时会重新构建本机 seckill 镜像。

脚本首次生成 .store-secret。它决定邮箱到用户 ID 的映射，勿提交、丢失或随意更换。网关不接受浏览器传入的用户 ID，写操作校验 Origin 和 X-Store-Action。验证码 5 分钟有效，60 秒后可重发，连续错 5 次失效。会话有效期 12 小时。管理接口默认关闭。未启用 STORE_DRIVER 的旧模式仅适合受信网络。

可在独立 Python 环境安装 playwright 并执行 `python -m playwright install chromium`，再运行 `python scripts/store-smoke.py`。每次会生成新邮箱并消耗一件测试库存，覆盖下单、重复支付确认、拒绝 mock 回调、验证码重放和退出后身份伪造。

## 自备邮箱和支付宝沙箱

本地脚本固定使用 Mailpit 和钱包。要切换，请在独立测试环境给对应进程配置下列变量，勿把密钥写进仓库或前端。

- 网关设置 STORE_IDENTITY_SECRET（至少 32 字节随机值）。外部邮箱设置 STORE_SMTP_ADDR（隐式 TLS，如 smtp.example.org:465）、STORE_SMTP_FROM、STORE_SMTP_USER、STORE_SMTP_PASSWORD（授权码）。请先确认邮箱支持此发送方式。邮箱验证不验证手机号。
- 网关和 support-service 同时设置 STORE_DRIVER=alipay_sandbox 和 STORE_ORIGIN（外网可达的 HTTPS 源地址，不含路径或末尾斜杠）。仅向外暴露网关。处理器、关单任务和 support-service 使用相同的 SECKILL_CLOSE_ORDER_DELAY，默认 10m。
- support-service 设置 ALIPAY_APP_ID、ALIPAY_SELLER_ID、ALIPAY_PRIVATE_KEY_FILE（应用私钥）、ALIPAY_PUBLIC_KEY_FILE（支付宝沙箱公钥）。两个文件只读挂载，使用对应沙箱的 RSA2 密钥。需自行取得沙箱账号和权限。已有数据库需先执行 support 的 004_checkout.sql 的 Up 段。
- WAP 收银台返回商城后查看订单。异步通知地址为 STORE_ORIGIN 加 /api/pay/notify/alipay_sandbox。保留 POST 表单原文，勿对通知添加浏览器登录要求。回跳页面不能作为支付凭据。验收时用沙箱买家支付，核对订单金额、交易号与状态，重放通知并测试漏通知查单。

当前只开放测试渠道。正式上线前仍需完成商户接入、退款与对账、支付成功与超时关单并发测试、跨服务故障补偿和持久化用户体系。不要向公网暴露 Mailpit、内部 RPC、数据库或旧版信任请求头的网关。
