# Docker Compose 部署方案

## 目标

本文档用于说明如何通过 Docker Compose 部署当前项目，并覆盖这 3 种场景：

1. 本地开发或本机联调
2. 服务器 / VPS / 常规 Linux 主机
3. NAS 环境

当前项目通过两个容器协同工作：

- `mihomo`
  - 实际负责代理转发
  - 读取 `config.yaml`
  - 暴露容器内控制器 `9090`
- `gateway`
  - 提供 HTTP 代理、SOCKS5 代理、后台和 API
  - 读取 `proxy.db`
  - 管理节点、订阅、Mihomo 配置同步

## 当前标准端口

部署成功后，对宿主机暴露的标准端口固定为：

- HTTP 代理：`3480`
- 后台与 API：`3481`
- SOCKS5 代理：`3482`

说明：

- `mihomo` 不直接暴露到宿主机
- `gateway` 通过 Docker network 内的服务名 `mihomo` 访问 Mihomo 控制器

## Compose 文件说明

仓库中当前有 3 份 Compose 文件：

### 1. `docker-compose.yml`

用途：

- 本地开发
- 本地联调
- 自己构建当前仓库代码并启动

特点：

- `gateway` 使用本地 `Dockerfile` 构建
- 宿主机挂载：
  - `./generated/proxy.db:/data/proxy.db`
  - `./generated/config.yaml:/config/config.yaml`

适用命令：

```bash
ADMIN_KEY=你的后台口令 docker compose up -d --build
```

### 2. `docker-compose.prod.yml`

用途：

- 服务器环境
- 不想在目标机器本地构建代码
- 直接使用已发布镜像

特点：

- `gateway` 使用远端镜像 `docker.cnb.cool/rich/public/mihomo-proxy:latest`
- 仍然使用当前目录下的 `generated/proxy.db` 和 `generated/config.yaml`

适用命令：

```bash
ADMIN_KEY=你的后台口令 docker compose -f docker-compose.prod.yml up -d
```

### 3. `docker-compose.nas.yml`

用途：

- NAS 环境
- 对“文件绑定文件”支持不稳定的面板环境

特点：

- Mihomo 挂载整个配置目录
- Gateway 同时挂载数据目录和配置目录
- Gateway 默认使用当前仓库代码本地构建
- 避免 NAS 面板对单文件挂载处理异常

适用命令：

```bash
docker compose -f docker-compose.nas.yml up -d --build
```

## 服务结构

### `mihomo` 容器

镜像：

- `metacubex/mihomo:latest`

职责：

- 加载 `config.yaml`
- 提供容器内 `9090` 控制器
- 真正承载节点 listener 和上游转发

健康检查：

- `http://127.0.0.1:9090/version`

### `gateway` 容器

本地开发：

- `mihomo-proxy-gateway:latest`

生产：

- `docker.cnb.cool/rich/public/mihomo-proxy:latest`

NAS：

- `mihomo-proxy-gateway:latest`（由当前仓库本地构建）

职责：

- HTTP 代理服务
- SOCKS5 代理服务
- 后台页面和管理 API
- 节点导入、订阅导入、Mihomo 配置同步

健康检查：

- `http://127.0.0.1:3481/healthz`

关键环境变量：

- `ADMIN_KEY`
  - 后台登录口令
- `MIHOMO_CONFIG_PATH=/config/config.yaml`
  - `gateway` 写入和读取的实际配置文件路径
- `MIHOMO_UPSTREAM_HOST=mihomo`
  - 让 `gateway` 通过 Docker network 内服务名访问 `mihomo`

这一项非常关键：

- 如果没设置 `MIHOMO_UPSTREAM_HOST=mihomo`
- `gateway` 会默认访问 `127.0.0.1:9090`
- 这样“同步后自动 reload Mihomo”会失败

## 部署前准备

### 通用前置要求

- Docker
- Docker Compose

### 后台口令

本地 / 普通服务器部署时，建议通过环境变量传：

```bash
ADMIN_KEY=你的后台口令
```

如果你习惯 `.env`，也可以在项目根目录写：

```bash
ADMIN_KEY=你的后台口令
```

注意：

- 当前仓库的 `.env.example` 默认值是 `123456`
- 建议你部署前改成自己的口令

## 本地开发部署

### 目录要求

本地部署依赖 `generated/` 下两个文件：

- `generated/config.yaml`
- `generated/proxy.db`

必须注意：

- 这两个路径必须是**文件**
- 不能是目录

如果它们被错误创建成目录，会出现：

1. `mihomo` 启动失败

典型报错：

```text
Parse config error: read /root/.config/mihomo/config.yaml: is a directory
```

2. `gateway` 启动失败

典型报错：

```text
init repository failed: ping sqlite failed: unable to open database file
```

### 推荐准备方式

先确保目录存在：

```bash
mkdir -p generated
```

然后确保 `config.yaml` 和 `proxy.db` 是文件：

```bash
test -f generated/config.yaml || cat > generated/config.yaml <<'YAML'
allow-lan: true
bind-address: "*"
mode: rule
log-level: info
ipv6: false
external-controller: 0.0.0.0:9090
proxies: []
proxy-groups:
  - name: DEFAULT
    type: select
    proxies:
      - DIRECT
rules:
  - MATCH,DIRECT
listeners: []
YAML

test -f generated/proxy.db || touch generated/proxy.db
```

### 启动

```bash
ADMIN_KEY=你的后台口令 docker compose up -d --build
```

### 查看状态

```bash
docker compose ps
```

预期：

- `mihomo` 为 `healthy`
- `gateway` 为 `healthy`

### 访问地址

- 后台页面：`http://127.0.0.1:3481/admin/`
- 健康检查：`http://127.0.0.1:3481/healthz`
- HTTP 代理：`127.0.0.1:3480`
- SOCKS5 代理：`127.0.0.1:3482`

## 普通服务器部署

如果你在服务器上部署，并且本机有代码仓库：

### 方案 A：本地构建镜像

```bash
ADMIN_KEY=你的后台口令 docker compose up -d --build
```

适合：

- 你会持续改代码
- 你需要随时重新构建

### 方案 B：直接使用发布镜像

```bash
ADMIN_KEY=你的后台口令 docker compose -f docker-compose.prod.yml up -d
```

适合：

- 你不想在目标机编译
- 你只想拉镜像并运行

### 目录要求

和本地开发一致：

- `generated/config.yaml` 必须存在且是文件
- `generated/proxy.db` 必须存在且是文件

## NAS 部署

NAS 环境优先使用：

```bash
docker compose -f docker-compose.nas.yml up -d --build
```

### 目录结构

默认目录：

- 配置目录：`/data/docker/mihomo-gateway/config`
- 数据目录：`/data/docker/mihomo-gateway/data`

你也可以通过环境变量覆盖：

- `NAS_CONFIG_DIR`
- `NAS_DATA_DIR`

### NAS 目录要求

配置目录中必须提前存在：

- `config.yaml`

数据目录必须可写，供 `gateway` 读写：

- `proxy.db`

如果数据目录为空也没关系，`gateway` 会创建数据库文件，但目录本身必须存在并可写。

补充说明：

- 当前 NAS compose 默认直接构建本地代码
- 这样可以避免发布镜像滞后于仓库代码时，首次空目录启动失败
- 如果你的 NAS 面板不支持本地构建，再考虑切回发布镜像方案

### NAS Compose 挂载关系

`mihomo`：

- `${NAS_CONFIG_DIR}:/root/.config/mihomo`

`gateway`：

- `${NAS_DATA_DIR}:/data/`
- `${NAS_CONFIG_DIR}:/config/`

所以：

- Mihomo 看到的实际配置文件是 `/root/.config/mihomo/config.yaml`
- Gateway 看到的实际配置文件是 `/config/config.yaml`
- 两者指向的是同一份宿主机目录内容

### NAS 部署后的验证

1. 打开后台：

```text
http://宿主机IP:3481/admin/
```

2. 登录后台后，执行一次“手动同步”

3. 确认 NAS 上的 `config.yaml` 出现：

- `proxies`
- `listeners`

4. 确认 `mihomo` 容器健康

## 标准更新流程

### 本地 / 服务器

如果代码已更新：

```bash
docker compose down
ADMIN_KEY=你的后台口令 docker compose up -d --build
```

如果用生产镜像：

```bash
docker compose -f docker-compose.prod.yml down
ADMIN_KEY=你的后台口令 docker compose -f docker-compose.prod.yml up -d
```

### NAS

```bash
docker compose -f docker-compose.nas.yml down
docker compose -f docker-compose.nas.yml up -d --build
```

如果你自行改回“发布镜像”方案，并且更新了远端镜像内容，建议先拉取：

```bash
docker compose -f docker-compose.nas.yml pull
docker compose -f docker-compose.nas.yml up -d
```

## 停止服务

### 本地默认 compose

```bash
docker compose down
```

### 生产 compose

```bash
docker compose -f docker-compose.prod.yml down
```

### NAS compose

```bash
docker compose -f docker-compose.nas.yml down
```

## 常见问题

### 1. `config.yaml: is a directory`

原因：

- `generated/config.yaml` 或 NAS 配置目录里的 `config.yaml` 被错误创建成目录

处理：

- 删除这个目录
- 重新创建同名文件

### 2. `proxy.db: unable to open database file`

原因常见有两种：

1. `generated/proxy.db` 被错误创建成目录
2. NAS 的数据目录没有写权限

处理：

- 确认 `proxy.db` 是文件，不是目录
- 确认宿主机目录可写

### 3. `mihomo reload failed: Put "http://127.0.0.1:9090/configs"...`

原因：

- `gateway` 没有通过 Docker network 去访问 `mihomo`

处理：

- 确认 compose 里 `gateway` 环境变量包含：

```yaml
MIHOMO_UPSTREAM_HOST: mihomo
```

### 4. 容器名冲突

典型报错：

```text
The container name "/proxy-gateway" is already in use
```

原因：

- 机器上残留了旧的同名容器

处理：

```bash
docker rm -f proxy-gateway mihomo-multi-socks mihomo-multi
```

然后重新执行 `docker compose up -d --build`

### 5. `mihomo` 容器 unhealthy

优先查：

```bash
docker logs mihomo-multi-socks
```

或：

```bash
docker logs mihomo-multi
```

重点看：

- `config.yaml` 是否能正常读取
- `9090` 控制器是否起来
- 配置文件语法是否正确

### 6. `gateway` 容器 restarting

优先查：

```bash
docker logs proxy-gateway
```

重点看：

- `proxy.db` 路径是否可读写
- `MIHOMO_CONFIG_PATH` 是否指向真实文件
- `MIHOMO_UPSTREAM_HOST` 是否已配置

### 7. 首次空目录启动时，`gateway` 报 `no such table: nodes`

典型报错：

```text
init repository failed: alter schema failed: SQL logic error: no such table: nodes (1)
```

常见场景：

- 使用 `docker-compose.prod.yml`
- 或者你把 `docker-compose.nas.yml` 改回了发布镜像方案
- 并且当前机器拉到的是旧的发布镜像
- 同时数据目录是第一次启动的空目录

原因：

- 当前仓库代码已经包含更完整的 schema 初始化逻辑
- 但目标机器上实际运行的发布镜像版本可能还没同步到这套逻辑

处理：

1. 先拉取最新发布镜像后重试
2. 如果当前仓库代码明显比发布镜像新，优先使用本地构建方式验证
3. 确认 `proxy.db` 所在目录可写，并且不是目录挂成文件的异常情况

## 建议的日常检查命令

查看容器状态：

```bash
docker compose ps
```

查看网关日志：

```bash
docker logs --tail 200 proxy-gateway
```

查看 Mihomo 日志：

```bash
docker logs --tail 200 mihomo-multi-socks
```

检查后台健康：

```bash
curl --noproxy '*' http://127.0.0.1:3481/healthz
```

检查端口：

```bash
nc -vz 127.0.0.1 3480
nc -vz 127.0.0.1 3481
nc -vz 127.0.0.1 3482
```

## 总结

如果你只记一套标准流程，优先记这个：

1. 准备好 `config.yaml` 文件和 `proxy.db` 文件
2. 用标准端口 `3480 / 3481 / 3482`
3. 启动：

```bash
ADMIN_KEY=你的后台口令 docker compose up -d --build
```

4. 确认：

```bash
docker compose ps
curl --noproxy '*' http://127.0.0.1:3481/healthz
```

5. 访问后台：

```text
http://宿主机IP:3481/admin/
```
