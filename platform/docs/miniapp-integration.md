# 驭浪智联 JT/T 808 平台 — 第三方小程序对接指南

本文档面向第三方小程序（微信小程序 / UniApp 等）及配套业务后端研发人员，说明如何接入 **驭浪智联 JT808 车联网平台（`yulang-gps-platform`）**，实现以下能力：

1. 通过设备 ID 查询设备档案、在线状态与最新位置快照
2. 订阅实时位置、上下线状态与报警推送（支持 **MQTT over WebSocket** 与 **平台 WebSocket** 双通道）
3. 查询历史轨迹、里程/速度统计、停留点与抽稀回放
4. 查询、统计及处理报警事件（终端报警 + PostGIS 电子围栏进出报警）
5. 坐标系说明与 WGS-84 → GCJ-02 纠偏工具函数

> **交互式在线接口文档**：平台部署后可直接访问 `https://gps.wmsa-surf.com/docs`（OpenAPI 3.0 规范位于 `/openapi.yaml`）。

---

## 一、推荐接入架构与网络前置准备

### 1.1 推荐架构（小程序 → 第三方业务后端 → 驭浪平台）

```mermaid
flowchart LR
    MP["微信小程序<br/>(WX Map / GCJ-02)"] -- "HTTPS 业务接口<br/>(用户态鉴权)" --> BIZ["第三方业务后端<br/>(持有 X-API-Key)"]
    BIZ -- "HTTPS + X-API-Key<br/>设备/轨迹/告警/指令" --> YL["驭浪 JT808 平台<br/>(:18080)"]
    MP -. "方案 A: wxs://.../mqtt<br/>订阅单台或多台设备" .-> MQ["Mosquitto MQTT Broker<br/>(WS :9001 / TCP :1883)"]
    MP -. "方案 B: wss://.../api/v1/ws" .-> YL
    YL -- "发布定位/状态/告警" --> MQ
```

> [!IMPORTANT]
> **安全建议**：
> - `X-API-Key` 属于组织级管理凭证（可访问该组织树下全部设备），**强烈建议仅保存在第三方业务后端**，由业务后端校验小程序用户的车辆归属权后再代理调用驭浪平台 REST API。
> - 若小程序直接连接 MQTT（Mosquitto），建议在生产环境配合业务后端中转，或为不同业务方分配独立受限的只读订阅凭据与 ACL。

### 1.2 微信小程序域名与 Nginx 反向代理参考

微信小程序线上环境强制要求 HTTPS 与 WSS（`request` 合法域名、`socket` 合法域名）：

- `https://gps.wmsa-surf.com/api/` → 反向代理到 `127.0.0.1:18080`
- `wss://gps.wmsa-surf.com/api/v1/ws` → 反向代理到 `127.0.0.1:18080`（平台 WebSocket）
- `wss://gps.wmsa-surf.com/mqtt` → 反向代理到 `127.0.0.1:9001`（Mosquitto MQTT over WebSocket）

Nginx 配置片段示例：

```nginx
server {
    listen 443 ssl http2;
    server_name gps.wmsa-surf.com;

    # ssl_certificate / ssl_certificate_key ...

    # 1. REST API 与平台 WebSocket
    location /api/ {
        proxy_pass http://127.0.0.1:18080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 120s;
    }

    # 2. Mosquitto MQTT over WebSocket (供小程序 mqtt.js 使用 wxs://.../mqtt 连接)
    location /mqtt {
        proxy_pass http://127.0.0.1:9001;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 300s;
    }
}
```

---

## 二、认证方式、设备标识与统一响应格式

### 2.1 认证方式

第三方系统对接推荐使用 **组织级 API Key**：

1. 登录管理后台 → **组织与权限** → **组织 API Key** → 点击 **生成 API Key**（选择所属组织及授权 `scopes`，密钥以 `ylg_` 开头，生成时仅展示一次）。
2. 调用 REST 接口时通过请求头传递：
   ```http
   X-API-Key: ylg_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
   ```
3. 建立平台 WebSocket 时可通过查询参数或请求头传递：
   - 请求头：`X-API-Key: ylg_...`
   - 或 URL 参数：`?api_key=ylg_...`

**小程序常用 API Key 推荐权限集合（`scopes`）**：

| 权限编码 | 说明 | 对应接口 |
| :--- | :--- | :--- |
| `device:read` | 查看设备详情、分页列表、指令日志 | `/api/v1/devices`、`/api/v1/devices/{id}`、`/api/v1/commands` |
| `location:read` | 实时位置、WebSocket 订阅、空间查车 | `/api/v1/realtime/devices`、`/api/v1/ws`、`/api/v1/spatial/*` |
| `trajectory:read` | 历史轨迹查询与统计 | `/api/v1/devices/{phone}/trajectory` |
| `alarm:read` | 报警列表与统计 | `/api/v1/alarms`、`/api/v1/alarms/stats` |
| `alarm:handle` | 标记单条/批量消警（可选） | `/api/v1/alarms/{id}/handle`、`/api/v1/alarms/batch-handle` |
| `geofence:read` | 查看电子围栏（可选） | `/api/v1/geofences` |
| `device:command` | 主动下发点名/文本/参数指令（可选） | `/api/v1/devices/{phone}/commands/*` |

> **多租户组织隔离规则**：API Key 仅可访问其**所属组织及下级子组织**内的设备、轨迹、围栏与报警数据，跨组织访问将返回 `403`。

### 2.2 统一响应体与错误码

所有 HTTP JSON 接口均返回统一信封：

```json
{
  "code": 0,
  "message": "ok",
  "data": {}
}
```

常见状态码：
- `code: 0`（HTTP 200）：成功
- `code: 400`（HTTP 400）：请求参数缺失或格式错误
- `code: 401`（HTTP 401）：未提供凭证、API Key 无效 / 已停用 / 已过期
- `code: 403`（HTTP 403）：缺少权限点（`scopes`）或跨组织越权访问
- `code: 404`（HTTP 404）：设备或资源不存在
- `code: 502`（HTTP 502）：向设备下发指令时设备离线或应答超时

### 2.3 设备标识说明（`id` 与 `phone` 的对应关系）

平台内每台终端包含两个常用标识：
- **`id`（`int64`）**：平台数据库主键（例如 `1`、`42`）。用于 `GET /api/v1/devices/{id}` 查询单台设备详情与实时状态。
- **`phone`（`string`）**：终端编号（JT/T 808 协议手机号字段，已去除前导 `0`，例如 `"13899990001"`）。用于 **历史轨迹查询**、**MQTT Topic 订阅**、**报警过滤** 与 **指令下发**。
- **`plate_no`（`string`）**：设备名称（对应 JT/T 808 协议中的车牌号字段，平台管理端统称为「设备名称」）。

> [!TIP]
> 如果小程序端只知道平台设备 `id`：先调用一次 `GET /api/v1/devices/{id}` 即可拿到该设备的 **`phone`** 和 **`org_id`**，随后即可用这两个字段去拼接 MQTT 订阅主题、查询历史轨迹与报警列表。

---

## 三、通过设备 ID 查询设备状态

### 3.1 查询单台设备详情与实时状态

- **接口**：`GET /api/v1/devices/{id}`
- **所需权限**：`device:read`

**请求示例**：

```bash
curl -s "https://gps.wmsa-surf.com/api/v1/devices/1" \
  -H "X-API-Key: ylg_your_api_key"
```

**响应示例**：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "id": 1,
    "org_id": 2,
    "org_name": "待分配设备池",
    "org_path": "/1/2/",
    "phone": "13899990001",
    "terminal_id": "SIM0001",
    "plate_no": "京A·88888",
    "plate_color": 1,
    "alias": "1号物流车",
    "manufacturer_id": "YLGPS",
    "terminal_model": "YL-SIM-2013",
    "protocol_version": 2,
    "auth_code": "13899990001",
    "online": true,
    "last_online_at": "2026-12-03T09:11:10+08:00",
    "last_offline_at": null,
    "last_gps_time": "2026-12-03T09:15:30+08:00",
    "last_lng": 116.395135,
    "last_lat": 39.907783,
    "last_altitude": 45,
    "last_speed": 55.0,
    "last_direction": 62,
    "last_alarm_sign": 0,
    "last_status_sign": 262147,
    "last_acc": true,
    "last_mileage": 102.4,
    "last_extras": {
      "mileage_km": 102.4,
      "gnss_satellites": 14
    },
    "remark": ""
  }
}
```

**关键状态字段说明**：
- `online`：当前 TCP 长连接是否在线（`true` 在线 / `false` 离线）
- `last_lng` / `last_lat`：最新 **WGS-84** 经纬度（若设备尚未上报过定位则为 `null`）
- `last_speed`：速度（单位 `km/h`）
- `last_direction`：航向角（`0 ~ 359` 度，正北为 `0` 顺时针）
- `last_acc`：ACC 点火状态（`true` 点火 / `false` 熄火）
- `last_alarm_sign`：JT808 报警位标志（`0` 表示当前无终端报警）
- `last_mileage`：累计里程（单位 `km`，来自附加信息 `0x01`）
- `protocol_version`：`1`=JT2011、`2`=JT2013、`3`=JT2019

### 3.2 批量/列表查询实时状态

当小程序首页需要展示车队全部车辆或按关键词搜索时，直接调用：

- **接口**：`GET /api/v1/realtime/devices`
- **所需权限**：`location:read`
- **查询参数**：
  - `org_id`（可选）：指定子组织 ID
  - `online`（可选）：`true` 或 `false`
  - `keyword`（可选）：匹配终端编号、设备名称、别名或原始标识

**响应 `data`**：包含 `total`（设备总数）、`online`（当前在线数）和 `items`（`DeviceSnapshot` 数组）。

### 3.3 空间查车（周边车辆 / 地图视野内车辆）

- **周边半径查车**：`GET /api/v1/spatial/nearby?lng=116.395&lat=39.907&radius_m=5000`（所需权限 `location:read`，基于 PostGIS `ST_DWithin`，按距离升序返回，每条含 `distance_m`）。
- **矩形/多边形框选查车**：`POST /api/v1/spatial/bbox`（所需权限 `location:read`）：
  ```json
  { "min_lng": 116.30, "min_lat": 39.80, "max_lng": 116.50, "max_lat": 40.00 }
  ```

---

## 四、订阅实时数据（位置 / 上下线 / 报警）

平台同时支持 **MQTT over WebSocket** 与 **平台原生 WebSocket** 两种实时推送方式。

### 4.1 方案 A：通过 MQTT 订阅（推荐小程序使用）

平台已将实时位置、状态和报警通过外部 **Mosquitto**（容器内 TCP `:1883`、WebSocket `:9001`）按组织与设备维度分发。小程序端可以直接按指定 `org_id` 和 `phone` 精准订阅单台或整个组织的设备消息，无需在客户端自己过滤无关流量。

#### Topic 命名规范

默认前缀为 `yulang/gps`（以服务端 `config.yaml` 中 `mqtt.topic_prefix` 为准）：

| 事件类型 | Topic 格式 | Retain 策略 | 说明 |
| :--- | :--- | :--- | :--- |
| **实时位置** | `yulang/gps/org/{org_id}/device/{phone}/location` | `false`（默认） | 终端 `0x0200` / `0x0704` 上报触发 |
| **上下线状态** | `yulang/gps/org/{org_id}/device/{phone}/status` | **`true`** | 终端上线/离线立即触发；订阅瞬间可收到最后一次在线状态 |
| **实时报警** | `yulang/gps/org/{org_id}/device/{phone}/alarm` | `false` | 终端置位报警或触发 PostGIS 电子围栏进出时触发 |

> 通配符订阅示例：
> - 订阅某台设备全部事件：`yulang/gps/org/2/device/13899990001/#`
> - 订阅某组织下全部设备定位：`yulang/gps/org/2/device/+/location`

#### 三类消息体 JSON 示例

所有消息外层均使用统一信封：

**1. 位置事件（`type: "location"`）**

```json
{
  "type": "location",
  "org_id": 2,
  "org_path": "/1/2/",
  "device_id": 1,
  "phone": "13899990001",
  "plate_no": "京A·88888",
  "timestamp": "2026-12-03T09:11:11.307Z",
  "data": {
    "gps_time": "2026-12-03T09:11:11+08:00",
    "server_time": "2026-12-03T09:11:11.307+08:00",
    "lng": 116.391275,
    "lat": 39.906217,
    "altitude": 45,
    "speed": 55,
    "direction": 62,
    "alarm_sign": 0,
    "status_sign": 262147,
    "acc": true,
    "located": true,
    "mileage": 10.2,
    "is_blind_upload": false,
    "extras": {
      "mileage_km": 10.2
    }
  }
}
```

**2. 上下线事件（`type: "status"`）**

```json
{
  "type": "status",
  "org_id": 2,
  "org_path": "/1/2/",
  "device_id": 1,
  "phone": "13899990001",
  "plate_no": "京A·88888",
  "timestamp": "2026-12-03T09:11:11.305+08:00",
  "data": {
    "online": true,
    "at": "2026-12-03T09:11:11.305+08:00"
  }
}
```

**3. 报警事件（`type: "alarm"`）**

```json
{
  "type": "alarm",
  "org_id": 2,
  "org_path": "/1/2/",
  "device_id": 1,
  "phone": "13899990001",
  "plate_no": "京A·88888",
  "timestamp": "2026-12-03T09:12:05.120+08:00",
  "data": {
    "alarm_id": 18,
    "alarm_source": "geofence",
    "alarm_type": "geofence_enter",
    "geofence_id": 3,
    "geofence_name": "北京核心区",
    "lng": 116.391275,
    "lat": 39.906217,
    "speed": 55,
    "gps_time": "2026-12-03T09:12:05+08:00"
  }
}
```

#### 微信小程序 `mqtt.js` 订阅代码示例

微信小程序中建议使用 `mqtt@4.x` 打包版（协议头使用 **`wxs://`**，Nginx 反代到 `:9001`）：

```javascript
// utils/mqttClient.js
import mqtt from './mqtt.min.js' // 微信小程序请使用兼容 wx.connectSocket 的 mqtt 4.x 浏览器构建版本
import { wgs84ToGcj02 } from './coord'

export function subscribeDeviceRealtime({ url, username, password, orgId, phone, onMessage }) {
  const client = mqtt.connect(url, {
    // 示例: url = 'wxs://gps.wmsa-surf.com/mqtt'
    username,
    password,
    clientId: `miniapp_${Date.now()}_${Math.random().toString(16).slice(2, 8)}`,
    clean: true,
    keepalive: 30,
    reconnectPeriod: 3000,
  })

  const topic = `yulang/gps/org/${orgId}/device/${phone}/#`

  client.on('connect', () => {
    client.subscribe(topic, { qos: 0 }, (err) => {
      if (err) console.error('MQTT 订阅失败', err)
    })
  })

  client.on('message', (_topic, payloadBuffer) => {
    try {
      const ev = JSON.parse(payloadBuffer.toString())
      if (ev.type === 'location' && ev.data) {
        const [gcjLng, gcjLat] = wgs84ToGcj02(ev.data.lng, ev.data.lat)
        ev.data.gcj_lng = gcjLng
        ev.data.gcj_lat = gcjLat
      }
      onMessage(ev)
    } catch (e) {
      console.warn('解析 MQTT 消息失败', e)
    }
  })

  return client
}
```

### 4.2 方案 B：通过平台原生 WebSocket 订阅（免 MQTT 账号）

如果不想额外对接 MQTT Broker，可直接连接平台内置的 WebSocket 接口：

- **连接地址**：`wss://gps.wmsa-surf.com/api/v1/ws?api_key=ylg_your_api_key`
- **所需权限**：`location:read`
- **特性**：
  - 服务端自动按 API Key 所属组织树（`CanAccessOrgPath`）过滤推送事件
  - 服务端每 `25s` 发送 Ping 保活，读取超时 `60s`
  - 推送消息体 JSON 结构与 MQTT 完全一致（`location` / `status` / `alarm`）
  - 注意：该通道推送当前 API Key 权限范围内的**全部设备**事件，小程序端需按 `ev.device_id === targetDeviceId` 或 `ev.phone === targetPhone` 过滤目标车辆。

**微信小程序原生 `wx.connectSocket` 示例**：

```javascript
const socketTask = wx.connectSocket({
  url: `wss://gps.wmsa-surf.com/api/v1/ws?api_key=${encodeURIComponent(apiKey)}`,
})

socketTask.onMessage((res) => {
  const ev = JSON.parse(res.data)
  if (ev.device_id !== targetDeviceId) return
  if (ev.type === 'location') {
    const [gcjLng, gcjLat] = wgs84ToGcj02(ev.data.lng, ev.data.lat)
    // 更新小程序 <map> markers
  }
})
```

---

## 五、查询历史轨迹（含统计与停留点）

- **接口**：`GET /api/v1/devices/{phone}/trajectory`
- **所需权限**：`trajectory:read`
- **前置步骤**：若只持有设备 `id`，先调用 `GET /api/v1/devices/{id}` 获取 `data.phone`。

### 5.1 请求参数

| 参数 | 类型 | 必填 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `start` | string | 否 | 24 小时前 | 开始时间，支持 RFC3339（`2026-12-03T00:00:00+08:00`）或 `2026-12-03 00:00:00`（GMT+8） |
| `end` | string | 否 | 当前时间 | 结束时间，格式同上 |
| `max_points` | int | 否 | `2000` | 返回点位上限。超过时自动启用 **Douglas-Peucker 抽稀**（始终保留起终点和所有报警点）；传 `0` 不抽稀 |
| `min_stop_sec` | int | 否 | `180` | 识别停留点的最小连续低速时长（单位：秒） |

### 5.2 请求与响应示例

```bash
curl -s "https://gps.wmsa-surf.com/api/v1/devices/13899990001/trajectory?start=2026-12-03%2008:00:00&end=2026-12-03%2012:00:00&max_points=1000&min_stop_sec=180" \
  -H "X-API-Key: ylg_your_api_key"
```

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "phone": "13899990001",
    "summary": {
      "raw_points": 3240,
      "returned_points": 864,
      "simplified": true,
      "distance_km": 42.68,
      "max_speed_kmh": 78.5,
      "avg_moving_speed_kmh": 46.2,
      "duration_sec": 7120,
      "start_time": "2026-12-03T08:02:11+08:00",
      "end_time": "2026-12-03T10:00:51+08:00",
      "stop_count": 1
    },
    "stops": [
      {
        "start_time": "2026-12-03T08:45:00+08:00",
        "end_time": "2026-12-03T08:52:10+08:00",
        "duration_sec": 430,
        "lng": 116.409,
        "lat": 39.904
      }
    ],
    "points": [
      {
        "id": 10241,
        "gps_time": "2026-12-03T08:02:11+08:00",
        "lng": 116.391275,
        "lat": 39.906217,
        "altitude": 45,
        "speed": 55.0,
        "direction": 62,
        "alarm_sign": 0,
        "status_sign": 262147,
        "acc": true,
        "located": true,
        "mileage": 10.2,
        "is_blind_upload": false,
        "extras": {
          "mileage_km": 10.2
        }
      }
    ]
  }
}
```

> [!TIP]
> **小程序渲染建议**：
> - 微信小程序 `<map>` 绘制 `polyline` 时，请将 `data.points` 中的每个 `(lng, lat)` 通过 `wgs84ToGcj02` 转换后再传入 `points: [{ latitude, longitude }]`。
> - 推荐设置 `max_points=500~1500`，既能保留转弯特征与报警点，又能防止小程序长轨迹渲染卡顿。

---

## 六、查询与处理报警事件

### 6.1 分页查询报警列表

- **接口**：`GET /api/v1/alarms`
- **所需权限**：`alarm:read`

**查询参数**：

| 参数 | 类型 | 说明 |
| :--- | :--- | :--- |
| `phone` | string | 按终端编号（`phone`）模糊搜索（**若按设备 ID 查该设备报警，请先查设备详情拿到 `phone`**） |
| `alarm_source` | string | 报警来源：`terminal`（终端上报）或 `geofence`（PostGIS 电子围栏触发） |
| `alarm_type` | string | 精确报警类型编码（见 6.4 节字典表） |
| `status` | int | 处理状态：`0` = 待处理，`1` = 已处理 |
| `start` / `end` | string | 按报警 `gps_time` 范围筛选（RFC3339 或 `YYYY-MM-DD HH:MM:SS`） |
| `org_id` | int64 | 按组织子树过滤 |
| `page` / `page_size` | int | 分页参数（默认 `page=1`，`page_size=20`，最大 `200`） |

**响应示例**：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "total": 2,
    "page": 1,
    "page_size": 20,
    "items": [
      {
        "id": 2,
        "device_id": 1,
        "org_id": 2,
        "org_name": "待分配设备池",
        "phone": "13899990001",
        "plate_no": "京A·88888",
        "alarm_source": "terminal",
        "alarm_type": "overspeed",
        "alarm_flag": 2,
        "geofence_id": null,
        "geofence_name": "",
        "lng": 116.395135,
        "lat": 39.907783,
        "speed": 85.0,
        "gps_time": "2026-12-03T09:15:30+08:00",
        "status": 0,
        "handled_by": null,
        "handled_at": null,
        "handle_remark": "",
        "detail": { "alarm_sign": 2 },
        "created_at": "2026-12-03T09:15:31+08:00"
      },
      {
        "id": 1,
        "device_id": 1,
        "org_id": 2,
        "org_name": "待分配设备池",
        "phone": "13899990001",
        "plate_no": "京A·88888",
        "alarm_source": "geofence",
        "alarm_type": "geofence_enter",
        "alarm_flag": 0,
        "geofence_id": 3,
        "geofence_name": "北京核心区",
        "lng": 116.391275,
        "lat": 39.906217,
        "speed": 55.0,
        "gps_time": "2026-12-03T09:12:05+08:00",
        "status": 0,
        "handled_by": null,
        "handled_at": null,
        "handle_remark": "",
        "detail": { "geofence_id": 3, "geofence_name": "北京核心区", "rule_type": "both" },
        "created_at": "2026-12-03T09:12:05+08:00"
      }
    ]
  }
}
```

### 6.2 报警统计概览

- **接口**：`GET /api/v1/alarms/stats`
- **所需权限**：`alarm:read`
- **返回字段**：`unhandled`（待处理总数）、`today_total`（今日报警总数）、`by_type`（各未处理 `alarm_type` 分组计数）。

### 6.3 单条 / 批量消警

- **单条消警**：`PUT /api/v1/alarms/{id}/handle`（权限 `alarm:handle`）
  ```json
  { "remark": "已电话联系司机确认" }
  ```
- **批量消警**：`POST /api/v1/alarms/batch-handle`（权限 `alarm:handle`）
  ```json
  { "ids": [1, 2], "remark": "批量确认处理" }
  ```

### 6.4 报警类型编码字典（`alarm_type`）

| 来源（`alarm_source`） | `alarm_type` | 含义 |
| :--- | :--- | :--- |
| `geofence` | `geofence_enter` | 进入电子围栏 |
| `geofence` | `geofence_exit` | 离开电子围栏 |
| `terminal` | `emergency_alarm` | 紧急报警（触动报警开关） |
| `terminal` | `overspeed` | 超速报警 |
| `terminal` | `fatigue_driving` | 疲劳驾驶报警 |
| `terminal` | `dangerous_alarm` | 危险预警 |
| `terminal` | `gnss_module_fault` | GNSS 模块发生故障 |
| `terminal` | `gnss_antenna_fault` | GNSS 天线未接或被剪断 |
| `terminal` | `gnss_antenna_short` | GNSS 天线短路 |
| `terminal` | `power_undervoltage` | 终端主电源欠压 |
| `terminal` | `power_off` | 终端主电源掉电 |
| `terminal` | `overspeed_warning` | 超速预警 |
| `terminal` | `fatigue_warning` | 疲劳驾驶预警 |
| `terminal` | `driving_timeout` | 当天累计驾驶超时 |
| `terminal` | `overtime_stop` | 超时停车 |
| `terminal` | `terminal_area_alarm` | 终端本地进出区域报警 |
| `terminal` | `terminal_route_alarm` | 终端本地进出路线报警 |
| `terminal` | `route_deviation` | 路线偏离报警 |
| `terminal` | `vehicle_stolen` | 车辆被盗 |
| `terminal` | `illegal_ignition` | 车辆非法点火 |
| `terminal` | `illegal_displacement` | 车辆非法位移 |
| `terminal` | `collision_warning` | 碰撞预警 |
| `terminal` | `rollover_warning` | 侧翻预警 |
| `terminal` | `illegal_door_open` | 非法开门报警 |

---

## 七、坐标系说明与 WGS-84 → GCJ-02 转换代码

> [!WARNING]
> 驭浪 JT808 平台所有接口（`last_lng`/`last_lat`、历史轨迹、报警坐标、电子围栏、MQTT/WebSocket 推送）**均返回原生 WGS-84 坐标**；而微信小程序内置 `<map>` 组件在国内（腾讯地图底图）使用的是 **GCJ-02（火星坐标系）**。若不转换直接落点，国内城市会出现约 `100~700 米` 的偏移。

可直接将以下无依赖工具函数放入小程序 `utils/coord.js`：

```javascript
const PI = Math.PI
const A = 6378245.0
const EE = 0.00669342162296594323

function outOfChina(lng, lat) {
  return lng < 72.004 || lng > 137.8347 || lat < 0.8293 || lat > 55.8271
}

function transformLat(x, y) {
  let ret = -100.0 + 2.0 * x + 3.0 * y + 0.2 * y * y + 0.1 * x * y + 0.2 * Math.sqrt(Math.abs(x))
  ret += ((20.0 * Math.sin(6.0 * x * PI) + 20.0 * Math.sin(2.0 * x * PI)) * 2.0) / 3.0
  ret += ((20.0 * Math.sin(y * PI) + 40.0 * Math.sin((y / 3.0) * PI)) * 2.0) / 3.0
  ret += ((160.0 * Math.sin((y / 12.0) * PI) + 320 * Math.sin((y * PI) / 30.0)) * 2.0) / 3.0
  return ret
}

function transformLng(x, y) {
  let ret = 300.0 + x + 2.0 * y + 0.1 * x * x + 0.1 * x * y + 0.1 * Math.sqrt(Math.abs(x))
  ret += ((20.0 * Math.sin(6.0 * x * PI) + 20.0 * Math.sin(2.0 * x * PI)) * 2.0) / 3.0
  ret += ((20.0 * Math.sin(x * PI) + 40.0 * Math.sin((x / 3.0) * PI)) * 2.0) / 3.0
  ret += ((150.0 * Math.sin((x / 12.0) * PI) + 300.0 * Math.sin((x / 30.0) * PI)) * 2.0) / 3.0
  return ret
}

/**
 * 将平台返回的 WGS-84 经纬度转换为微信小程序 <map> 使用的 GCJ-02 经纬度
 * @param {number} lng
 * @param {number} lat
 * @returns {[number, number]} [gcjLng, gcjLat]
 */
export function wgs84ToGcj02(lng, lat) {
  if (outOfChina(lng, lat)) return [lng, lat]
  let dLat = transformLat(lng - 105.0, lat - 35.0)
  let dLng = transformLng(lng - 105.0, lat - 35.0)
  const radLat = (lat / 180.0) * PI
  let magic = Math.sin(radLat)
  magic = 1 - EE * magic * magic
  const sqrtMagic = Math.sqrt(magic)
  dLat = (dLat * 180.0) / (((A * (1 - EE)) / (magic * sqrtMagic)) * PI)
  dLng = (dLng * 180.0) / ((A / sqrtMagic) * Math.cos(radLat) * PI)
  return [lng + dLng, lat + dLat]
}
```

---

## 八、常用扩展接口与联调提示

- **电子围栏查询**：`GET /api/v1/geofences`（权限 `geofence:read`，返回围栏中心点/GeoJSON/启用状态及绑定的设备 ID 列表）
- **点名定位指令（`0x8201`）**：`POST /api/v1/devices/{phone}/commands/query-location`（权限 `device:command`，同步等待终端回传 `0x0201` 最新位置，超时 `5s`）
- **下发调度文本（`0x8300`）**：`POST /api/v1/devices/{phone}/commands/text`，请求体 `{"text": "请靠边停车", "display": true, "tts": true, "urgent": false}`
- **无真机联调**：可在管理后台 **模拟终端** 页面或调用 `POST /api/v1/simulator/start` 启动模拟 JT808 终端，即可端到端验证小程序实时订阅、轨迹查询与报警推送全链路。
