# 部署目录

Kustomize base + overlays 结构，由 ArgoCD 从本仓库直接拉取并同步到家里 NAS 的 k3s 集群。

## 目录结构

```text
deploy/
├── infra/                 # 基础设施（独立 ArgoCD 应用，如 infra-dev）
│   ├── base/              # postgres / redis / nats / etcd
│   └── overlays/          # dev / test / prod，只差命名空间
├── apps/base/             # 八个业务服务 + 数据库迁移 Job + Ingress
└── overlays/              # 业务应用的三套环境（命名空间 + 镜像地址）
    ├── dev/
    ├── test/
    └── prod/
```

基建和业务各一个 Application（infra-dev + seckill-dev），升级中间件不会触发业务应用
重建，各自同步各自的。要加新中间件（比如 nacos）：往 `infra/base/` 丢一个 yaml 并在
其 kustomization.yaml 登记，再给三个 overlay 同步即可。

服务配置沿用各服务 `configs/config.docker.yaml`（构建时打进镜像），里面用裸主机名
`redis / etcd / nats / postgres` 访问基础设施——k8s 侧把同名 Service 建在同一命名空间，
配置无需改动即可生效。

## 发布流水线

```mermaid
flowchart LR
    A[工作分支合入 develop] --> B[GitHub Actions<br/>构建+测试]
    B --> C[8 个服务镜像<br/>推送到 ACR martindeep-dev]
    C --> D[在独立分支更新 overlays/dev 标签<br/>merge --no-ff 合回 develop]
    D --> E[ArgoCD 检测到变更<br/>自动同步]
    E --> F[db-migrate Job<br/>建库+灌迁移]
    F --> G[k3s 滚动更新<br/>dev 命名空间]
```

环境与分支的对应（改动一律走工作分支合入环境分支）：

| 环境 | 命名空间 | ACR 命名空间 | 环境分支 |
|---|---|---|---|
| dev | dev | martindeep-dev | develop |
| test | test | martindeep-test | test |
| prod | prod | martindeep-prod | main |

镜像标签统一为 `sha-<commit>`；也可以在 Actions 页面 workflow_dispatch 手动指定环境。

本地渲染校验（configMapGenerator 引用了仓库内 base 目录之外的迁移文件，需要放开限制）：

```bash
go run sigs.k8s.io/kustomize/kustomize/v5@v5.7.1 build \
  --load-restrictor LoadRestrictionsNone deploy/overlays/dev
```

ArgoCD 侧需要同样的设置（argocd-cm 里 `kustomize.buildOptions: --load-restrictor LoadRestrictionsNone`）。

## 数据库迁移

`apps/base/migrate-job.yaml` 是 ArgoCD Sync hook，每次同步前跑一遍：先幂等建库
（init-databases.sql），再按服务灌迁移（只执行 `-- +migrate Down` 之前的 Up 部分，与
scripts/run-migrations.sh 规则一致）。迁移 SQL 通过 configMapGenerator 直接引用
`services/*/db/migrations/` 的文件，**新增迁移文件时要在 `apps/base/kustomization.yaml`
登记**（configMapGenerator 不支持通配符）。stock-service 当前没有迁移文件。

## ArgoCD 接入

每个环境两个 Application：infra-dev 管中间件，seckill-dev 管业务，都指向本仓库
（公开仓库，无需凭证），dev 跟踪 develop 分支：

```bash
kubectl apply -n argocd -f - <<'EOF'
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: infra-dev
spec:
  project: default
  source:
    repoURL: https://github.com/Martindeeepdark/seckill-go
    targetRevision: develop
    path: deploy/infra/overlays/dev
  destination:
    server: https://kubernetes.default.svc
    namespace: dev
  syncPolicy:
    automated:
      prune: true
      selfHeal: true
    syncOptions:
      - CreateNamespace=true
---
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: seckill-dev
spec:
  project: default
  source:
    repoURL: https://github.com/Martindeeepdark/seckill-go
    targetRevision: develop
    path: deploy/overlays/dev
  destination:
    server: https://kubernetes.default.svc
    namespace: dev
  syncPolicy:
    automated:
      prune: true
      selfHeal: true
    syncOptions:
      - CreateNamespace=true
EOF
```

test / prod 环境把 name、path、targetRevision 换成对应的（test / main）即可。

## 私有镜像拉取

ACR 仓库默认私有，八个业务 Deployment 的 pod 模板里都引用了 `imagePullSecrets:
acr-cred`（见 apps/base/*.yaml）。这个 Secret 含 ACR 凭证，不进仓库，在每个命名空间
手工创建一次：

```bash
kubectl -n dev create secret docker-registry acr-cred \
  --docker-server=crpi-9l667k73ul010x9p.cn-beijing.personal.cr.aliyuncs.com \
  --docker-username=Martindeep \
  --docker-password=<ACR 访问凭证里的固定密码>
```

test / prod 命名空间启用时同样各建一份。基础设施镜像（postgres/redis/nats/etcd）来自
公共仓库，不需要凭证。

## GitHub Actions 所需 secrets

仓库 Settings → Secrets and variables → Actions：

- `ACR_USERNAME`：ACR 用户名（Martindeep）
- `ACR_PASSWORD`：ACR 访问凭证固定密码
