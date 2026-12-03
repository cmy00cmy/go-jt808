# 驭浪智联 JT/T 808 平台 — 部署、运维与升级移交手册

本文档面向平台运维工程师、研发接手人员及系统管理员，涵盖 **驭浪智联 JT/T 808 车联网平台（`yulang-gps-platform`）** 的生产拓扑、零基础部署、日常运维、数据库备份恢复、版本升级与快速回滚、故障应急及移交核对清单。

---

## 一、系统架构与移交资产总览

### 1.1 生产部署拓扑

平台采用 **宿主机 Nginx（TLS 终结 + 反向代理）+ 统一 Docker Compose（3 容器同网桥）** 架构运行，所有容器均配置 `restart: unless-stopped` 且 `docker.service` 已开启开机自启。

```mermaid
flowchart TB
    DEV["JT/T 808 车载终端<br/>TCP :808 (明文)"] --> P808["宿主端口 0.0.0.0:808 -> 容器 :808"]
    WEB["管理后台浏览器 / 第三方业务 / 小程序<br/>HTTPS :443 (gps.wmsa-surf.com)"] --> NGX["宿主机 Nginx + Certbot SSL<br/>/etc/nginx/sites-enabled/yulang-gps"]

    NGX -- "/* & /api/v1/ws & /docs" --> PLAT
    NGX -- "/mqtt (WSS 代理)" --> MQ

    subgraph COMPOSE["Docker Network: yulang-gps-net (/home/ubuntu/yulang-gps)"]
        P808 --> PLAT["yulang-gps-platform<br/>Alpine + 单二进制 + go:embed 前端<br/>(:808 / :18080)"]
        PLAT -- "postgis:5432" --> PG["yulang-postgis-dev<br/>postgis/postgis:16-3.4<br/>(宿主仅绑定 127.0.0.1:5433)"]
        PLAT -- "tcp://mosquitto:1883" --> MQ["yulang-mosquitto-dev<br/>eclipse-mosquitto:2<br/>(:1883 / WS :9001)"]
    end

    DEVOPS["运维工程师本机"] -. "SSH 隧道 127.0.0.1:5433" .-> PG
```

### 1.2 核心移交资产清单

| 资产类别 | 地址 / 路径 | 说明 |
| :--- | :--- | :--- |
| **代码仓库** | `https://github.com/cmy00cmy/go-jt808.git` | 当前主力开发分支：`dev`（平台全部源码位于 `platform/` 目录） |
| **生产服务器** | `ubuntu@43.142.114.211` | Ubuntu + Docker Engine + Nginx + Certbot |
| **正式访问域名** | `https://gps.wmsa-surf.com/` | 管理后台首页；`/docs` 为 OpenAPI 3.0 在线文档 |
| **808 接入端点** | `gps.wmsa-surf.com:808`（备用 `43.142.114.211:808`） | 标准 JT/T 808 TCP 长连接 |
| **小程序 WSS 端点** | `wss://gps.wmsa-surf.com/api/v1/ws` / `wxs://gps.wmsa-surf.com/mqtt` | 平台 WS / Mosquitto MQTT over WebSocket |
| **部署栈目录** | `/home/ubuntu/yulang-gps/` | Docker Compose、配置、二进制、Mosquitto 配置与运维脚本 |
| **Nginx 站点配置** | `/etc/nginx/sites-available/yulang-gps` | 软链至 `/etc/nginx/sites-enabled/yulang-gps`（与原有 `surfie` 站点共存互不干扰） |
| **HTTPS 证书路径** | `/etc/letsencrypt/live/gps.wmsa-surf.com/` | 由 `certbot.timer` 自动续期 |
| **配套技术文档** | `platform/docs/miniapp-integration.md`<br>`platform/docs/device-setup-guide.md` | 小程序对接指南、JT/T 808 硬件终端配置指南 |

### 1.3 端口与防火墙暴露矩阵

| 端口 | 协议 | 宿主监听范围 | 用途 | 外网安全组要求 |
| :---: | :---: | :--- | :--- | :--- |
| **`80`** | TCP | `0.0.0.0:80` | HTTP 301 重定向至 HTTPS / ACME 证书续期校验 | **开放** |
| **`443`** | TCP | `0.0.0.0:443` | Nginx HTTPS、WSS、REST API 与管理后台 | **开放** |
| **`808`** | TCP | `0.0.0.0:808` | JT/T 808 车载终端直接上报端口 | **开放** |
| **`1883`** | TCP | `0.0.0.0:1883` | Mosquitto MQTT Broker（带账号密码鉴权） | 按需开放（仅外部后端直连 MQTT 时需放行） |
| **`9001`** | TCP | `0.0.0.0:9001` | Mosquitto WebSocket 原始端口（外网推荐走 Nginx `/mqtt` `443`） | 建议防火墙限制仅本机/内网 |
| **`18080`** | TCP | `0.0.0.0:18080` | 平台 HTTP/WS 端口（外网推荐统一走 Nginx `443`） | 建议防火墙限制仅本机/内网 |
| **`5433`** | TCP | **`127.0.0.1:5433`** | PostgreSQL + PostGIS 映射端口 | **禁止外网暴露**，仅限本机或 SSH 隧道访问 |

### 1.4 生产目录结构与敏感文件（`/home/ubuntu/yulang-gps/`）

```text
/home/ubuntu/yulang-gps/
├── .env                         # [权限 600] PG 库名/用户/密码环境变量（严禁入库或外泄）
├── .env.example                 # 环境变量模板
├── config.yaml                  # [权限 600] 平台主配置（含 DB DSN、JWT 密钥、MQTT 凭据）
├── docker-compose.yml           # 三容器统一编排（postgis + mosquitto + platform）
├── Dockerfile.platform          # Alpine 3.21 运行镜像构建文件
├── bin/
│   ├── yulang-gps-platform      # 当前运行的 Linux amd64 静态编译二进制（含嵌入前端）
│   └── yulang-gps-platform.bak  # 上一版本备份（用于快速回滚）
├── initdb/                      # PG 首次初始化 SQL 脚本
├── mosquitto/config/
│   ├── mosquitto.conf           # Mosquitto 监听 1883/9001，allow_anonymous false
│   └── passwd                   # [权限 600] Mosquitto 哈希密码文件
└── scripts/
    ├── start.sh                 # 启动全栈并检查状态
    ├── stop.sh                  # 仅停止 platform（保持 PG/Mosquitto 运行）
    ├── restart.sh               # 重新构建并热重启 platform 容器
    ├── status.sh                # 一键巡检服务、端口与 /api/v1/health
    └── enable-https.sh          # Certbot 一键申请/部署 HTTPS 证书
```

**持久化 Docker 卷**：
- `yulang-gps_yulang_pgdata`：PostgreSQL + PostGIS 全量数据（务必纳入定期备份，**禁止**随意执行 `docker compose down -v`）。
- `yulang-gps_yulang_mosquitto_data`：Mosquitto 持久化会话与 Retain 消息（含设备最后上下线状态）。

---

## 二、从零部署指南（新服务器迁移 / 灾备重建）

### 2.1 基础环境前置要求

1. **生产宿主机（Ubuntu 22.04 / 24.04 x86_64）**：
   - 安装 Docker Engine 与 Docker Compose v2 插件，并设置开机自启：
     ```bash
     sudo systemctl enable --now docker
     ```
   - 安装 Nginx 与 Certbot（`nginx` + `certbot` + `python3-certbot-nginx`）。
   - 域名解析 `A` 记录已指向服务器公网 IP，且云安全组已放行 `80`、`443`、`808`。
2. **构建机（本机 Windows / Linux / macOS）**：
   - Go `1.25+`（生产验证版本 `1.27.4`）、Node.js `20+` 与 `pnpm`。

### 2.2 编译构建平台可执行文件

前端已通过 `//go:embed all:dist` 打包进单个 Go 静态二进制，**服务器无需安装 Node.js 或 Go**：

```bash
# 1. 构建 Vue 3 前端（输出到 platform/internal/webui/dist 并生成 version.json）
cd go-jt808/platform/web
pnpm install --frozen-lockfile
pnpm build

# 2. 运行全量 Go 单元测试并交叉编译 Linux amd64 静态二进制
cd ../
go test -count=1 ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/yulang-gps-platform ./cmd/server
```

### 2.3 初始化服务器目录与配置文件

1. **创建目录与拷贝编排文件**：
   - 将仓库中的 [docker-compose.yml](file:///e:/yulangGPS/go-jt808/platform/docker-compose.yml)、[Dockerfile.platform](file:///e:/yulangGPS/go-jt808/platform/deploy/Dockerfile.platform)、`deploy/*.sh` 拷贝到 `/home/ubuntu/yulang-gps/`（脚本放入 `scripts/` 并执行 `chmod +x scripts/*.sh`）。
   - 将编译产物 `build/yulang-gps-platform` 上传至 `/home/ubuntu/yulang-gps/bin/yulang-gps-platform` 并赋予执行权限。

2. **创建 `/home/ubuntu/yulang-gps/.env`（权限设为 `600`）**：
   ```env
   POSTGRES_DB=yulang_gps
   POSTGRES_USER=yulang_admin
   POSTGRES_PASSWORD=<强随机密码>
   POSTGRES_PORT=5433
   MQTT_PORT=1883
   MQTT_WS_PORT=9001
   JT808_PORT=808
   HTTP_PORT=18080
   ```

3. **配置 Mosquitto（`/home/ubuntu/yulang-gps/mosquitto/config/`）**：
   - `mosquitto.conf` 开启 `1883`（MQTT）和 `9001`（WebSocket），设置 `allow_anonymous false`、`password_file /mosquitto/config/passwd`、`persistence true`。
   - 先临时启动 `mosquitto` 生成账号密码（详见 `3.5` 节），赋予平台服务及小程序客户端独立凭据。

4. **创建 `/home/ubuntu/yulang-gps/config.yaml`（权限设为 `600`）**：
   重点配置项如下（完整模板见 [config.example.yaml](file:///e:/yulangGPS/go-jt808/platform/config.example.yaml)）：

   | 配置键 | 生产推荐值 | 说明 |
   | :--- | :--- | :--- |
   | `server.http_addr` / `jt808_addr` | `":18080"` / `":808"` | HTTP API 与 JT808 监听地址 |
   | `server.jt808_idle_timeout_sec` | `180` | 终端无报文空闲断线时间（秒） |
   | `server.mode` | `"release"` | Gin 运行模式，生产务必设为 `release` |
   | `database.dsn` | `postgresql://<USER>:<PWD>@postgis:5432/<DB>?sslmode=disable` | 容器内使用服务名 `postgis:5432` |
   | `database.auto_migrate` | `true` | 启动时自动建表与创建初始管理员 |
   | `database.partition_retention_days` | `0`（或按需设为 `90`/`180`） | `device_locations` 日分区保留天数，`0` 表示永久保留 |
   | `ingest.auto_onboard` | `true`（运维初期）/ `false`（严格管控） | 是否允许未知终端自动建档（可在后台实时开关） |
   | `ingest.alarm_cooldown_sec` | `300` | 同设备同类型终端告警防抖冷却窗口（秒） |
   | `auth.jwt_secret` | `<32位以上随机密钥>` | **首次上线务必替换为高强度随机串** |
   | `mqtt.enable` / `mqtt.mode` | `true` / `"external"` | 使用容器内 `mosquitto` 服务 |
   | `mqtt.broker` | `"tcp://mosquitto:1883"` | 容器内通过服务名直连 Mosquitto |

### 2.4 启动容器并配置 Nginx + HTTPS

```bash
# 1. 启动全部 3 个容器并校验健康状态
/home/ubuntu/yulang-gps/scripts/start.sh

# 2. 部署 Nginx 反向代理（勿删除同机其他业务站点如 surfie）
sudo cp nginx-yulang-gps.conf /etc/nginx/sites-available/yulang-gps
sudo ln -sf /etc/nginx/sites-available/yulang-gps /etc/nginx/sites-enabled/yulang-gps
sudo nginx -t && sudo systemctl reload nginx

# 3. 申请并启用 Let's Encrypt HTTPS（前提：域名 DNS 已生效）
/home/ubuntu/yulang-gps/scripts/enable-https.sh ops@example.com
```

> [!CAUTION]
> 首次登录管理后台后，务必立即修改默认超级管理员 `admin` 的密码，并检查是否已替换 `config.yaml` 中的 `jwt_secret`。

---

## 三、日常运维手册

### 3.1 启停与状态巡检

| 操作 | 命令 | 说明 |
| :--- | :--- | :--- |
| **一键健康巡检** | `/home/ubuntu/yulang-gps/scripts/status.sh` | 检查 `docker.service` 自启、三容器状态、5 个关键端口及 `/api/v1/health` |
| **启动全栈** | `/home/ubuntu/yulang-gps/scripts/start.sh` | `docker compose up -d` 启动数据库、MQTT 与平台 |
| **重启平台服务** | `/home/ubuntu/yulang-gps/scripts/restart.sh` | 仅重建/重启 `yulang-gps-platform`（不影响 DB 和 Mosquitto） |
| **暂停平台服务** | `/home/ubuntu/yulang-gps/scripts/stop.sh` | 仅停止 `yulang-gps-platform` |
| **彻底重启三容器** | `cd /home/ubuntu/yulang-gps && docker compose restart` | 仅在修改 `.env` / `mosquitto.conf` 后使用；修改 `.env` 需 `docker compose up -d` |

> [!WARNING]
> 若要下线维护，**切勿**随意运行 `docker compose down -v`（`-v` 参数会删除 `yulang_pgdata` 数据卷导致全量轨迹与设备档案丢失）。

### 3.2 健康检查与日志排查

1. **外部 HTTPS 巡检**（从任意运维机）：
   - 健康接口：`curl -fsS https://gps.wmsa-surf.com/api/v1/health`
     重点关注：`database: "ok"`、`mqtt.connected: true`、`mqtt.dropped == 0`、`ingest.dropped == 0`。
   - 前端版本清单：`curl -fsS https://gps.wmsa-surf.com/version.json`
   - JT808 808 端口连通性（PowerShell）：`Test-NetConnection -ComputerName gps.wmsa-surf.com -Port 808`

2. **查看各组件实时日志**：
   ```bash
   # 平台主程序（JT808 收包、HTTP、MQTT、电子围栏引擎）
   docker logs -f --tail 200 yulang-gps-platform

   # PostgreSQL + PostGIS 日志
   docker logs -f --tail 100 yulang-postgis-dev

   # Mosquitto MQTT 日志
   docker logs -f --tail 100 yulang-mosquitto-dev

   # Nginx 访问与错误日志
   sudo tail -f /var/log/nginx/access.log /var/log/nginx/error.log
   ```

### 3.3 数据库运维（分区管理与备份恢复）

1. **分区机制与磁盘容量控制**：
   - `device_locations` 按天自动创建 `RANGE` 分区（默认前瞻/回看各 7 天，每天由平台后台定时维护）。
   - 查看当前分区占用与总大小：
     ```bash
     set -a && source /home/ubuntu/yulang-gps/.env && set +a
     docker exec -e PGPASSWORD="$POSTGRES_PASSWORD" yulang-postgis-dev \
       psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c \
       "SELECT pg_size_pretty(pg_database_size('$POSTGRES_DB')) AS db_size, COUNT(*) AS partitions FROM pg_inherits WHERE inhparent = 'device_locations'::regclass;"
     ```
   - 如未来磁盘增长需自动清理过期历史轨迹，可将 `config.yaml` 中 `database.partition_retention_days` 设为保留天数（如 `180`），重启平台即可自动 `DROP TABLE` 过期日分区（毫秒级释放磁盘，无 `VACUUM` 锁表风险）。

2. **在线全库备份（推荐每日凌晨 crontab 定时执行）**：
   ```bash
   mkdir -p /home/ubuntu/yulang-gps/backups
   set -a && source /home/ubuntu/yulang-gps/.env && set +a
   docker exec -e PGPASSWORD="$POSTGRES_PASSWORD" yulang-postgis-dev \
     pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc -Z 6 \
     > "/home/ubuntu/yulang-gps/backups/yulang_gps_$(date +%Y%m%d_%H%M%S).dump"
   # 仅保留最近 14 天备份文件
   find /home/ubuntu/yulang-gps/backups -name "yulang_gps_*.dump" -mtime +14 -delete
   ```

3. **灾备恢复示例**：
   ```bash
   set -a && source /home/ubuntu/yulang-gps/.env && set +a
   cat /home/ubuntu/yulang-gps/backups/yulang_gps_YYYYMMDD_HHMMSS.dump | \
     docker exec -i -e PGPASSWORD="$POSTGRES_PASSWORD" yulang-postgis-dev \
     pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists
   ```

4. **本地通过 SSH 隧道安全连库**（严禁把 `5433` 改为 `0.0.0.0`）：
   - Windows 本机运行 [dev-tunnel.ps1](file:///e:/yulangGPS/go-jt808/platform/scripts/dev-tunnel.ps1)（或 `ssh -N -L 5433:127.0.0.1:5433 ubuntu@43.142.114.211`），随后连接 `127.0.0.1:5433`。

### 3.4 后台系统运行配置与 MQTT 账号管理

1. **后台运行参数热管理**：
   - 登录 `https://gps.wmsa-surf.com/` → **组织与权限 → 系统运行与配置**，可在线动态切换 **未知终端自动建档开关**、更新 **天地图 Token (`tk`)**、查看 **MQTT 实时发布/丢弃/错误计数** 以及签发/吊销 **组织级 API Key**。
2. **新增或重置 Mosquitto 客户端账号**（如新增第三方小程序只读账号）：
   ```bash
   # 在容器内追加/更新账号（切勿覆盖现有 yulang_platform 账号，不要加 -c 参数）
   docker exec -it yulang-mosquitto-dev mosquitto_passwd /mosquitto/config/passwd <new_username>
   docker kill -s HUP yulang-mosquitto-dev
   ```

### 3.5 HTTPS 证书自动续期校验

Certbot 安装后已自动启用 `certbot.timer` 定期续期，建议定期验证：
```bash
systemctl status certbot.timer --no-pager
sudo certbot renew --dry-run
```

---

## 四、版本升级与快速回滚指南

### 4.1 升级前检查清单

1. 若本次升级含数据库表结构变更，先按 `3.3` 节执行一次 `pg_dump` 备份。
2. 确认待发布的 Git 分支已通过本地前端构建与全部 Go 单元测试。
3. 本平台内置**前端版本检测机制**：升级重启完成且 `/version.json` 变化后，已打开旧页面的浏览器在用户切回标签页时会自动弹窗并在 3 秒后自动刷新，无需人工逐个通知用户强刷。

### 4.2 方式 A：Windows 一键自动化升级（推荐）

在仓库内直接运行 [deploy.ps1](file:///e:/yulangGPS/go-jt808/platform/scripts/deploy.ps1)：

```powershell
powershell -ExecutionPolicy Bypass -File e:\yulangGPS\go-jt808\platform\scripts\deploy.ps1
```

脚本会自动完成以下全流程：
1. 构建 Vue 3 前端（`pnpm build`，嵌入 `internal/webui/dist` 与新 `version.json`）。
2. 运行 Go 全量单元测试并交叉编译 Linux `amd64` 静态二进制。
3. 通过 `tar.exe` + `scp` 安全上传压缩包至服务器 `/tmp/deploy-bundle.tar.gz`。
4. 自动将服务器旧二进制备份为 `bin/yulang-gps-platform.bak`，原子替换为新版本，重建并重启 `yulang-gps-platform` 容器后执行 `status.sh` 巡检。

### 4.3 方式 B：跨平台手动分步升级

```bash
# 1. 本地编译
cd go-jt808/platform/web && pnpm build
cd .. && go test -count=1 ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/yulang-gps-platform ./cmd/server
tar -czf build/deploy-bundle.tar.gz build/yulang-gps-platform deploy/Dockerfile.platform deploy/*.sh
scp build/deploy-bundle.tar.gz ubuntu@43.142.114.211:/tmp/deploy-bundle.tar.gz

# 2. 登录服务器备份旧包、替换并重启（单次 SSH 执行避免触发限频）
ssh ubuntu@43.142.114.211 '
set -euo pipefail
mkdir -p /tmp/yulang-deploy-stage
tar -xzf /tmp/deploy-bundle.tar.gz -C /tmp/yulang-deploy-stage
rm -f /tmp/deploy-bundle.tar.gz
cp -f /home/ubuntu/yulang-gps/bin/yulang-gps-platform /home/ubuntu/yulang-gps/bin/yulang-gps-platform.bak
mv -f /tmp/yulang-deploy-stage/build/yulang-gps-platform /home/ubuntu/yulang-gps/bin/yulang-gps-platform.new
cp -f /tmp/yulang-deploy-stage/deploy/Dockerfile.platform /home/ubuntu/yulang-gps/Dockerfile.platform
cp -f /tmp/yulang-deploy-stage/deploy/*.sh /home/ubuntu/yulang-gps/scripts/
rm -rf /tmp/yulang-deploy-stage
chmod +x /home/ubuntu/yulang-gps/scripts/*.sh /home/ubuntu/yulang-gps/bin/yulang-gps-platform.new
mv -f /home/ubuntu/yulang-gps/bin/yulang-gps-platform.new /home/ubuntu/yulang-gps/bin/yulang-gps-platform
/home/ubuntu/yulang-gps/scripts/restart.sh
'
```

### 4.4 升级后验收与 10 秒快速回滚

1. **升级验收**：
   - `curl -fsS https://gps.wmsa-surf.com/version.json` 确认 `version` 与 `built_at` 已更新。
   - `curl -fsS https://gps.wmsa-surf.com/api/v1/health` 确认 `status: "ok"`、`database: "ok"`、`mqtt.connected: true`。
   - 观察 `devices_online` 在 30~60 秒（一个心跳周期）内陆续重连恢复。
2. **快速回滚（仅限代码回退且无破坏性表结构变更时）**：
   ```bash
   ssh ubuntu@43.142.114.211 '
   set -euo pipefail
   cp -f /home/ubuntu/yulang-gps/bin/yulang-gps-platform.bak /home/ubuntu/yulang-gps/bin/yulang-gps-platform
   /home/ubuntu/yulang-gps/scripts/restart.sh
   '
   ```
   若升级前修改过数据库 Schema，需先用 `3.3` 节的 `.dump` 文件恢复数据库再执行回滚重启。

---

## 五、常见运维故障应急排查

| 故障现象 | 常见原因 | 排查与处置动作 |
| :--- | :--- | :--- |
| **`yulang-gps-platform` 不断重启或状态异常** | 1. `config.yaml` 格式错误或 DB/MQTT 密码不匹配<br>2. 端口冲突 | 执行 `docker logs --tail 100 yulang-gps-platform` 查看启动报错；核对 `/home/ubuntu/yulang-gps/config.yaml` 与 `.env` |
| **MQTT 状态显示 `connected: false`** | 1. `yulang-mosquitto-dev` 未启动<br>2. `config.yaml` 中 MQTT 账号密码与 `mosquitto/config/passwd` 不匹配 | 确认 `yulang-mosquitto-dev` 状态为 `healthy`；确认 `broker` 为 `"tcp://mosquitto:1883"`（容器内勿填 `127.0.0.1`） |
| **所有终端离线，808 端口连不上** | 1. 云防火墙/安全组未放行 TCP `808`<br>2. 平台容器未运行 | 执行 `scripts/status.sh` 确认 `0.0.0.0:808` 监听正常，并从外部用 `Test-NetConnection` 测试 |
| **浏览器访问域名返回 `502` 或显示其他网站** | 1. 平台容器正在重启或端口未监听 `18080`<br>2. Nginx `server_name` 未命中导致走入 `default_server` | 检查 `sudo nginx -t`、`sudo tail -n 50 /var/log/nginx/error.log` 及 `/etc/nginx/sites-enabled/yulang-gps` |
| **磁盘空间占用持续升高** | `device_locations` 历史日分区未清理，或容器日志膨胀 | 开启 `partition_retention_days` 自动清理过期分区；检查 `docker system df` 与 `/var/lib/docker/containers/` 日志体积 |
| **短时间内频繁 SSH 连不上报 `Connection closed`** | 宿主机 SSH 安全策略对高频短连接限流 | 合并远程指令在单次 SSH 会话中执行，两次 `scp`/`ssh` 间隔保持 `5` 秒以上 |

---

## 六、移交核对清单（Handover Checklist）

- [ ] **服务器权限移交**：确认接手方拥有 `43.142.114.211` SSH 登录凭证及 `sudo` 权限，并建议吊销或轮换临时 SSH 公钥。
- [ ] **密码与密钥轮换**：修改管理后台 `admin` 登录密码、替换 `config.yaml` 中的 `auth.jwt_secret`（轮换后所有在线后台用户需重新登录），并妥善保管 `.env`、数据库密码与 Mosquitto 密码。
- [ ] **三方凭证核对**：确认天地图 `tk`、各接入业务方的组织 `X-API-Key` 及小程序 MQTT 只读账号清单已完成交接记录。
- [ ] **定时备份落地**：确认已配置好 `pg_dump` 每日定时备份任务并演练过一次 `pg_restore` 恢复验证。
- [ ] **告警与域名监控**：确认已配置外部拨测监控 `https://gps.wmsa-surf.com/api/v1/health` 与证书到期巡检（`certbot.timer`）。
- [ ] **代码仓库交接**：确认接手方拥有 `https://github.com/cmy00cmy/go-jt808.git` 访问权限，熟悉 `dev` 分支开发、单测及 `deploy.ps1` 发布流程。
