<template>
  <div class="monitor-wrap">
    <!-- Left Device Panel -->
    <div class="device-sidebar page-card">
      <div class="kpi-row">
        <div class="kpi-box">
          <div class="kpi-val">{{ devices.length }}</div>
          <div class="kpi-label">设备总数</div>
        </div>
        <div class="kpi-box online">
          <div class="kpi-val">{{ onlineCount }}</div>
          <div class="kpi-label">在线</div>
        </div>
        <div class="kpi-box">
          <div class="kpi-val" :style="{ color: wsConnected ? '#10b981' : '#f59e0b' }">
            {{ wsConnected ? '实时' : '重连' }}
          </div>
          <div class="kpi-label">WS 通道</div>
        </div>
      </div>

      <el-input
        v-model="keyword"
        placeholder="搜索设备名称/终端编号/别名"
        clearable
        size="small"
        style="margin-bottom: 8px"
        @input="loadDevices"
      />
      <el-segmented v-model="onlineFilter" :options="onlineOptions" size="small" block style="margin-bottom: 10px" @change="loadDevices" />

      <div class="device-list">
        <div
          v-for="d in devices"
          :key="d.phone"
          class="device-item"
          :class="{ active: selectedDevice?.phone === d.phone }"
          @click="selectDevice(d)"
        >
          <div class="device-item-top">
            <span class="dot" :class="{ on: d.online, alarm: d.last_alarm_sign > 0 }"></span>
            <span class="plate">{{ d.plate_no || d.alias || d.phone }}</span>
            <el-tag size="small" :type="d.online ? 'success' : 'info'" effect="plain">
              {{ d.online ? `${d.last_speed.toFixed(1)} km/h` : '离线' }}
            </el-tag>
          </div>
          <div class="device-item-sub">
            <span>{{ d.phone }}</span>
            <span>{{ d.org_name }}</span>
          </div>
        </div>
        <el-empty v-if="devices.length === 0" description="暂无匹配设备" :image-size="64" />
      </div>
    </div>

    <!-- Map Canvas -->
    <div class="map-panel page-card">
      <div class="map-toolbar">
        <div class="toolbar-left">
          <el-radio-group v-model="mapLayerMode" size="small" @change="onLayerChange">
            <el-radio-button value="vec">天地图矢量</el-radio-button>
            <el-radio-button value="img">天地图影像</el-radio-button>
          </el-radio-group>

          <el-button-group size="small">
            <el-button :type="spatialMode === 'nearby' ? 'primary' : 'default'" @click="toggleSpatialMode('nearby')">
              周边查车 ({{ nearbyRadiusM }}m)
            </el-button>
            <el-button :type="spatialMode === 'bbox' ? 'primary' : 'default'" @click="toggleSpatialMode('bbox')">
              当前视口框选查车
            </el-button>
            <el-button v-if="spatialResults !== null" @click="clearSpatial">清除检索</el-button>
          </el-button-group>

          <el-input-number v-if="spatialMode === 'nearby'" v-model="nearbyRadiusM" :min="200" :max="50000" :step="500" size="small" style="width: 120px" />
        </div>

        <div class="toolbar-right">
          <el-tag v-if="!hasTiandituToken" type="warning" size="small">
            未配置天地图 Token，当前显示 OSM 开发底图
          </el-tag>
          <el-button
            size="small"
            :type="alarmPopupEnabled ? 'warning' : 'info'"
            plain
            @click="toggleAlarmPopup"
          >
            {{ alarmPopupEnabled ? '告警弹窗: 开' : '告警弹窗: 关' }}
          </el-button>
          <el-button size="small" @click="fitAll">全局视角</el-button>
          <el-button size="small" type="primary" plain @click="loadDevices">刷新</el-button>
        </div>
      </div>

      <div ref="mapEl" class="map-canvas"></div>

      <!-- Spatial Results Overlay -->
      <div v-if="spatialResults !== null" class="spatial-overlay">
        <div class="spatial-head">
          <span>空间检索结果（{{ spatialResults.length }} 台）</span>
          <el-button link size="small" @click="clearSpatial">关闭</el-button>
        </div>
        <div v-for="item in spatialResults" :key="item.phone" class="spatial-row" @click="focusCoords(item.last_lng, item.last_lat)">
          <span>{{ item.plate_no || item.phone }}</span>
          <span v-if="item.distance_m !== undefined">{{ Math.round(item.distance_m) }} m</span>
          <span v-else>{{ item.last_speed?.toFixed?.(1) ?? 0 }} km/h</span>
        </div>
        <div v-if="spatialResults.length === 0" class="spatial-empty">范围内暂无带定位的车辆</div>
      </div>
    </div>
  </div>

  <!-- Selected Vehicle Drawer -->
  <el-drawer v-model="drawerVisible" :title="selectedDevice ? (selectedDevice.plate_no || selectedDevice.phone) : '设备详情'" size="380px">
    <template v-if="selectedDevice">
      <el-descriptions :column="1" border size="small">
        <el-descriptions-item label="终端编号">{{ selectedDevice.phone }}</el-descriptions-item>
        <el-descriptions-item label="设备名称">{{ selectedDevice.plate_no || '-' }}</el-descriptions-item>
        <el-descriptions-item label="所属组织">{{ selectedDevice.org_name }}</el-descriptions-item>
        <el-descriptions-item label="在线状态">
          <el-tag :type="selectedDevice.online ? 'success' : 'info'" size="small">
            {{ selectedDevice.online ? '在线' : '离线' }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="ACC 状态">{{ selectedDevice.last_acc ? '点火 (ON)' : '熄火 (OFF)' }}</el-descriptions-item>
        <el-descriptions-item label="速度 / 方向">{{ selectedDevice.last_speed.toFixed(1) }} km/h · {{ selectedDevice.last_direction }}°</el-descriptions-item>
        <el-descriptions-item label="WGS-84 坐标">
          {{ selectedDevice.last_lng?.toFixed(6) ?? '-' }}, {{ selectedDevice.last_lat?.toFixed(6) ?? '-' }}
        </el-descriptions-item>
        <el-descriptions-item label="总里程">{{ selectedDevice.last_mileage.toFixed(1) }} km</el-descriptions-item>
        <el-descriptions-item label="最后定位时间">{{ formatTime(selectedDevice.last_gps_time) }}</el-descriptions-item>
      </el-descriptions>

      <div style="margin-top: 16px; display: flex; flex-direction: column; gap: 10px">
        <el-button type="primary" @click="goTrajectory(selectedDevice.phone)">查看历史轨迹回放</el-button>
        <el-button v-if="auth.hasPerm('geofence:write')" @click="goDrawGeofence(selectedDevice.phone)">
          在此设备周围绘制围栏
        </el-button>
        <el-button :disabled="!selectedDevice.online" @click="sendQueryLocation(selectedDevice.phone)">
          点名查询位置 (0x8201)
        </el-button>
        <div style="display: flex; gap: 8px">
          <el-input v-model="quickText" placeholder="输入下发文本内容..." size="small" />
          <el-button size="small" type="warning" :disabled="!selectedDevice.online" @click="sendText(selectedDevice.phone)">
            下发文本 (0x8300)
          </el-button>
        </div>
      </div>
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import L from 'leaflet'
import { ElMessage } from 'element-plus'
import http from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { createTiandituMap, createVehicleDivIcon, type TiandituMapController } from '@/composables/useTiandituMap'
import { formatAlarmType } from '@/utils/alarmLabels'
import type { DeviceSnapshot } from '@/types'

const router = useRouter()
const auth = useAuthStore()

const mapEl = ref<HTMLElement | null>(null)
let mapCtrl: TiandituMapController | null = null
const markers = new Map<string, L.Marker>()
let searchLayer: L.Layer | null = null

const hasTiandituToken = ref(true)
const mapLayerMode = ref<'vec' | 'img'>('vec')
const devices = ref<DeviceSnapshot[]>([])
const keyword = ref('')
const onlineFilter = ref('all')
const onlineOptions = [
  { label: '全部', value: 'all' },
  { label: '在线', value: 'true' },
  { label: '离线', value: 'false' },
]
const selectedDevice = ref<DeviceSnapshot | null>(null)
const drawerVisible = ref(false)
const quickText = ref('')
const wsConnected = ref(false)
const alarmPopupEnabled = ref(localStorage.getItem('yulang_alarm_popup') !== '0')
const alarmToastAt = new Map<string, number>()
let ws: WebSocket | null = null
let reconnectTimer: number | null = null
let isUnmounted = false

function toggleAlarmPopup() {
  alarmPopupEnabled.value = !alarmPopupEnabled.value
  localStorage.setItem('yulang_alarm_popup', alarmPopupEnabled.value ? '1' : '0')
  ElMessage.info(alarmPopupEnabled.value ? '已开启实时告警弹窗' : '已静音实时告警弹窗（仍可在告警中心查看）')
}

const spatialMode = ref<'none' | 'nearby' | 'bbox'>('none')
const nearbyRadiusM = ref(3000)
const spatialResults = ref<any[] | null>(null)

const onlineCount = computed(() => devices.value.filter((d) => d.online).length)

function formatTime(t?: string) {
  return t ? new Date(t).toLocaleString() : '-'
}

async function loadDevices() {
  const params: Record<string, string> = {}
  if (keyword.value.trim()) params.keyword = keyword.value.trim()
  if (onlineFilter.value !== 'all') params.online = onlineFilter.value
  const data: any = await http.get('/realtime/devices', { params })
  devices.value = data?.items || []
  syncMarkers()
}

function syncMarkers() {
  if (!mapCtrl) return
  const seen = new Set<string>()
  for (const d of devices.value) {
    if (d.last_lng == null || d.last_lat == null) continue
    seen.add(d.phone)
    upsertMarker(d)
  }
  for (const [phone, mk] of markers.entries()) {
    if (!seen.has(phone)) {
      mapCtrl.map.removeLayer(mk)
      markers.delete(phone)
    }
  }
}

function upsertMarker(d: DeviceSnapshot) {
  if (!mapCtrl || d.last_lng == null || d.last_lat == null) return
  const label = d.plate_no || d.alias || d.phone
  const icon = createVehicleDivIcon(label, d.online, d.last_alarm_sign > 0, d.last_direction)
  const existing = markers.get(d.phone)
  if (existing) {
    existing.setLatLng([d.last_lat, d.last_lng])
    existing.setIcon(icon)
  } else {
    const mk = L.marker([d.last_lat, d.last_lng], { icon })
      .addTo(mapCtrl.map)
      .on('click', () => {
        const cur = devices.value.find((x) => x.phone === d.phone) || d
        selectedDevice.value = cur
        drawerVisible.value = true
      })
    markers.set(d.phone, mk)
  }
}

function selectDevice(d: DeviceSnapshot) {
  selectedDevice.value = d
  drawerVisible.value = true
  if (mapCtrl && d.last_lng != null && d.last_lat != null) {
    mapCtrl.map.setView([d.last_lat, d.last_lng], Math.max(mapCtrl.map.getZoom(), 14))
  }
}

function focusCoords(lng?: number, lat?: number) {
  if (mapCtrl && lng != null && lat != null) {
    mapCtrl.map.setView([lat, lng], 15)
  }
}

function fitAll() {
  if (!mapCtrl) return
  const pts: L.LatLngExpression[] = []
  devices.value.forEach((d) => {
    if (d.last_lng != null && d.last_lat != null) pts.push([d.last_lat, d.last_lng])
  })
  if (pts.length > 0) {
    mapCtrl.map.fitBounds(L.latLngBounds(pts), { padding: [40, 40], maxZoom: 15 })
  }
}

function onLayerChange(mode: 'vec' | 'img') {
  mapCtrl?.setBaseLayer(mode)
}

async function toggleSpatialMode(mode: 'nearby' | 'bbox') {
  if (spatialMode.value === mode) {
    clearSpatial()
    return
  }
  spatialMode.value = mode
  if (mode === 'nearby') {
    ElMessage.info('请在地图上点击任意位置进行周边查车')
  } else if (mode === 'bbox' && mapCtrl) {
    const b = mapCtrl.map.getBounds()
    const data: any = await http.post('/spatial/bbox', {
      min_lng: b.getWest(),
      min_lat: b.getSouth(),
      max_lng: b.getEast(),
      max_lat: b.getNorth(),
    })
    spatialResults.value = data?.items || []
    if (searchLayer) mapCtrl.map.removeLayer(searchLayer)
    searchLayer = L.rectangle(b, { color: '#2563eb', weight: 2, fillOpacity: 0.08 }).addTo(mapCtrl.map)
  }
}

function clearSpatial() {
  spatialMode.value = 'none'
  spatialResults.value = null
  if (searchLayer && mapCtrl) {
    mapCtrl.map.removeLayer(searchLayer)
    searchLayer = null
  }
}

function cleanupWS() {
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
  if (ws) {
    ws.onopen = null
    ws.onclose = null
    ws.onmessage = null
    ws.close()
    ws = null
  }
  wsConnected.value = false
}

function connectWS() {
  if (isUnmounted || !auth.token) return
  cleanupWS()
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const url = `${proto}//${window.location.host}/api/v1/ws?token=${encodeURIComponent(auth.token)}`
  const sock = new WebSocket(url)
  ws = sock
  sock.onopen = () => {
    if (isUnmounted || ws !== sock) return
    wsConnected.value = true
  }
  sock.onclose = () => {
    if (ws === sock) {
      ws = null
    }
    wsConnected.value = false
    if (!isUnmounted) {
      reconnectTimer = window.setTimeout(connectWS, 3000)
    }
  }
  sock.onmessage = (ev) => {
    try {
      const msg = JSON.parse(ev.data)
      if (msg.type === 'location') {
        const idx = devices.value.findIndex((d) => d.phone === msg.phone)
        const p = msg.data
        if (idx >= 0) {
          const cur = {
            ...devices.value[idx],
            online: true,
            last_lng: p.lng,
            last_lat: p.lat,
            last_speed: p.speed,
            last_direction: p.direction,
            last_alarm_sign: p.alarm_sign,
            last_acc: p.acc,
            last_mileage: p.mileage,
            last_gps_time: p.gps_time,
          }
          devices.value[idx] = cur
          upsertMarker(cur)
          if (selectedDevice.value?.phone === cur.phone) {
            selectedDevice.value = cur
          }
        } else {
          loadDevices()
        }
      } else if (msg.type === 'status') {
        const idx = devices.value.findIndex((d) => d.phone === msg.phone)
        if (idx >= 0) {
          devices.value[idx] = { ...devices.value[idx], online: Boolean(msg.data?.online) }
          upsertMarker(devices.value[idx])
        } else {
          loadDevices()
        }
      } else if (msg.type === 'alarm') {
        if (!alarmPopupEnabled.value) return
        const alarmType = msg.data?.alarm_type || ''
        const key = `${msg.phone || ''}:${alarmType}`
        const now = Date.now()
        const lastAt = alarmToastAt.get(key) || 0
        if (now - lastAt < 60_000) return
        alarmToastAt.set(key, now)
        ElMessage({
          type: 'warning',
          grouping: true,
          duration: 4000,
          showClose: true,
          message: `告警 [${msg.plate_no || msg.phone}]: ${formatAlarmType(alarmType)}`,
        })
      }
    } catch {
      // ignore malformed ws message
    }
  }
}

function goTrajectory(phone: string) {
  router.push({ path: '/trajectory', query: { phone } })
}

function goDrawGeofence(phone: string) {
  router.push({ path: '/geofences', query: { phone } })
}

async function sendQueryLocation(phone: string) {
  const res: any = await http.post(`/devices/${phone}/commands/query-location`)
  ElMessage.success(`点名成功: ${res.lng?.toFixed(6)}, ${res.lat?.toFixed(6)} (${res.speed} km/h)`)
}

async function sendText(phone: string) {
  if (!quickText.value.trim()) {
    ElMessage.warning('请输入文本内容')
    return
  }
  await http.post(`/devices/${phone}/commands/text`, { text: quickText.value.trim(), display: true, tts: true })
  ElMessage.success('文本指令下发成功')
  quickText.value = ''
}

onMounted(async () => {
  await auth.fetchPublicConfig()
  if (mapEl.value) {
    mapCtrl = createTiandituMap(mapEl.value, auth.mapConfig.tianditu_token)
    hasTiandituToken.value = mapCtrl.hasTiandituToken
    mapCtrl.map.on('click', async (e: L.LeafletMouseEvent) => {
      if (spatialMode.value !== 'nearby' || !mapCtrl) return
      const { lng, lat } = e.latlng
      if (searchLayer) mapCtrl.map.removeLayer(searchLayer)
      searchLayer = L.circle([lat, lng], { radius: nearbyRadiusM.value, color: '#2563eb', fillOpacity: 0.12 }).addTo(mapCtrl.map)
      const data: any = await http.get('/spatial/nearby', {
        params: { lng, lat, radius_m: nearbyRadiusM.value },
      })
      spatialResults.value = data?.items || []
    })
  }
  await loadDevices()
  fitAll()
  connectWS()
})

onBeforeUnmount(() => {
  isUnmounted = true
  cleanupWS()
  mapCtrl?.destroy()
})
</script>

<style scoped>
.monitor-wrap {
  display: grid;
  grid-template-columns: 310px 1fr;
  gap: 12px;
  height: calc(100vh - 84px);
}
.device-sidebar {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.kpi-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
  margin-bottom: 12px;
}
.kpi-box {
  background: #f8fafc;
  border-radius: 8px;
  padding: 8px;
  text-align: center;
}
.kpi-val {
  font-size: 18px;
  font-weight: 700;
  color: #0f172a;
}
.kpi-box.online .kpi-val {
  color: #10b981;
}
.kpi-label {
  font-size: 11px;
  color: #64748b;
}
.device-list {
  flex: 1;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.device-item {
  padding: 9px 10px;
  border-radius: 8px;
  border: 1px solid #e2e8f0;
  cursor: pointer;
  transition: all 0.15s;
}
.device-item:hover,
.device-item.active {
  border-color: #2563eb;
  background: #eff6ff;
}
.device-item-top {
  display: flex;
  align-items: center;
  gap: 6px;
}
.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #94a3b8;
  flex-shrink: 0;
}
.dot.on {
  background: #10b981;
}
.dot.alarm {
  background: #ef4444;
}
.plate {
  font-weight: 600;
  font-size: 13px;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.device-item-sub {
  margin-top: 4px;
  display: flex;
  justify-content: space-between;
  font-size: 11px;
  color: #64748b;
}
.map-panel {
  position: relative;
  display: flex;
  flex-direction: column;
  padding: 10px;
}
.map-toolbar {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
}
.toolbar-left,
.toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}
.map-canvas {
  flex: 1;
  border-radius: 8px;
  overflow: hidden;
  min-height: 400px;
}
.spatial-overlay {
  position: absolute;
  right: 22px;
  top: 62px;
  z-index: 1000;
  width: 260px;
  max-height: 300px;
  overflow-y: auto;
  background: rgba(255, 255, 255, 0.96);
  border-radius: 8px;
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.18);
  padding: 10px;
}
.spatial-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 6px;
}
.spatial-row {
  display: flex;
  justify-content: space-between;
  padding: 6px 8px;
  border-radius: 6px;
  font-size: 12px;
  cursor: pointer;
}
.spatial-row:hover {
  background: #eff6ff;
}
.spatial-empty {
  font-size: 12px;
  color: #64748b;
  padding: 8px 0;
}
</style>
