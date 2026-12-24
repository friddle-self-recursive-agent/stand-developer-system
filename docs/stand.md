# 开发工作台

## 启动

使用 Go 1.22.5 或更新版本。以下命令按需下载、编译并启动服务。Go 模块缓存可以复用已下载的源码。测试环境建议将 `@master` 替换为审核过的提交 SHA。

```sh
go run github.com/friddle-self-recursive-agent/stand-developer-system/cmd/stand@master
```

默认入口为 `http://127.0.0.1:7811/#/dev-overview`。本地源码可用 `go run ./cmd/stand`。在没有上游的情况下可以检查页面、路由、探针和操作清单，数据区会提示连接状态。服务不会自动连接任何线上实例。

包含开发流水线、构建指标、提交回执、交付与版本。概览从共享快照、指标和内部交付接口取数。OneDev 的七个操作既可由本地进程执行，也可按名称授权给服务。

本地使用 `curl`、`ONEDEV_URL` 和 `ONEDEV_TOKEN`。原有 `devctl` 设置 `ONEDEV_CHANNEL=http` 后也可使用同一服务。`stand-developer-runtime` Secret 需要 `url`、`onedev-token`、`token`、`tls.crt`、`tls.key`。模板只开放项目、构建查询。创建议题需要单独授权 `onedev-issue-create`，长时间构建观察需要匹配网关超时。

## 分开的 Pod

`Dockerfile.stand` 打包独立工作台，`deploy/stand.yaml` 提供两个副本和一个 ClusterIP Service。在新环境准备镜像、Secret、DNS 与可信证书后使用。清单中的 `core-api:8080` 是示例地址。服务不在副本内保存 Chat、审批或工作流记录，多副本共用配置的 Core 和外部提供方。

```sh
docker build -f Dockerfile.stand -t stand-developer-system:stand-local .
```

| 设置 | 作用 |
| --- | --- |
| `STAND_LISTEN` | 监听地址。容器内默认 `0.0.0.0:8080` |
| `STAND_CORE_URL` | 共享 API 的 HTTP(S) 源地址。只转发本工作台需要的 `/v1` 模块。未配置时返回 503 |
| `STAND_CORE_PUBLIC_URL` | 浏览器可访问的 Core 源地址，用于工作流详情、会话、审批和登录等深链接 |
| `STAND_DEVELOPER_PUBLIC_URL`、`STAND_DEPLOY_PUBLIC_URL`、`STAND_USER_PUBLIC_URL` | 可选的跨工作台链接，使用浏览器可访问的源地址。集群可通过 `stand-public-links` ConfigMap 配置 |
| `STAND_REMOTE_OPS` | 逗号分隔的允许远程调用的操作。省略时不开放操作 |
| `STAND_TOKEN_FILE`、`STAND_TOKEN` | 服务间 Bearer 令牌，优先从文件读取。每个服务独立配置 |
| `STAND_CA_FILE` | 调用端可指定目标 Stand 的 PEM 格式私有 CA 证书包。指定后只信任该证书包且强制 HTTPS，证书须匹配 Service 域名 |
| `STAND_TLS_CERT`、`STAND_TLS_KEY` | 服务端证书和私钥路径，须成对配置 |

在新环境中，`STAND_CORE_URL` 可指向集群内部 Service。打开会话和审批等详情还需设置 `STAND_CORE_PUBLIC_URL`，例如 `https://core.test.example`。浏览器经同源入口发出请求。入口需接入现有登录体系，保证各工作台可取得有效用户会话。上游校验权限，代理保留用户 Cookie 和 Authorization，丢弃客户端自报的 `X-Core-Subject`。请在入口限制 `/ops/` 仅供服务间访问。令牌不用作浏览器登录。HTTPS 默认校验证书。只有在已有加密服务网格保护的内部通信中才可显式设置 `STAND_TRUSTED_HTTP=1`。

## 本地调用与远程调用

`stand ops` 输出本地操作和可远程授权的操作。`invoke` 从标准输入读取 JSON，成功返回 `{"ok":true,"result":...}`。也可省略操作名并输入 `{"op":"onedev-project-get","payload":{"id":23}}`。默认在本机执行，设置 `STAND_ENDPOINT` 后向目标 Service 发出单次 `POST /ops/{op}`。三个仓库的调用端可互用。远程失败不会自动重试或改用本机执行。

```sh
go run ./cmd/stand ops
echo '{"id":23}' | go run ./cmd/stand invoke onedev-project-get
echo '{"id":23}' | STAND_ENDPOINT=https://stand-developer STAND_TOKEN_FILE=/run/client/token go run ./cmd/stand invoke onedev-project-get
```

`GET /healthz` 和 `GET /readyz` 检查工作台进程，成功返回 204。`GET /stand.json` 返回系统名、连接配置状态和操作清单。上游数据可用性需单独核对。操作请求最大 2 MiB，结果最大 16 MiB。

## 更新与验证

页面源码位于 `web/src/screens`。`web/upstream.mjs` 记录 Console 提交和同步清单。`node web/build.mjs` 在临时目录读取该版本的共享前端库，使用其锁文件安装依赖，重新生成 `cmd/stand/public/stand.js` 与 `stand.css`。运行时不依赖 Node。可设置 `STAND_CONSOLE_SOURCE` 指向本地 Git 仓库。使用 `--sync` 将覆盖清单中的页面和同步样式，先保存本地修改，再复核差异。

```sh
go test ./...
go vet ./...
node web/build.mjs
git diff --exit-code -- cmd/stand/public
```
