<template>
  <div class="traj-page">
    <!-- Query Filter Bar -->
    <div class="page-card filter-bar">
      <el-select v-model="selectedPhone" filterable placeholder="选择设备" style="width: 220px">
        <el-option
          v-for="d in deviceList"
          :key="d.phone"
          :label="`${d.plate_no || d.phone} (${d.phone})`"
          :value="d.phone"
        />
      </el-select>
      <el-date-picker
        v-model="dateRange"
        type="datetimerange"
        range-separator="至"
        start-placeholder="开始时间"
        end-placeholder="结束时间"
        value-format="YYYY-MM-DD HH:mm:ss"
      />
      <el-input-number v-model="maxPoints" :min="0" :max="20000" :step="500" style="width: 140px" />
      <span class="hint">抽稀上限 (0不抽稀)</span>
      <el-button type="primary" :loading="loading" @click="queryTrajectory">查询轨迹</el-button>
    </div>

    <!-- Summary KPI Cards -->
    <div v-if="result" class="kpi-grid">
      <div class="page-card kpi-card">
        <div class="k-label">行驶里程</div>
        <div class="k-val">{{ result.summary.distance_km }} <span>km</span></div>
      </div>
      <div class="page-card kpi-card">
        <div class="k-label">最高 / 平均速度</div>
        <div class="k-val">{{ result.summary.max_speed_kmh }} / {{ result.summary.avg_moving_speed_kmh }} <span>km/h</span></div>
      </div>
      <div class="page-card kpi-card">
        <div class="k-label">轨迹点 (原始 / 展示)</div>
        <div class="k-val">{{ result.summary.raw_points }} / {{ result.summary.returned_points }}</div>
      </div>
      <div class="page-card kpi-card">
        <div class="k-label">停留次数 / 总时长</div>
        <div class="k-val">{{ result.summary.stop_count }} 次 · {{ formatDuration(result.summary.duration_sec) }}</div>
      </div>
    </div>

    <!-- Map + Playback Bar -->
    <div class="page-card map-box">
      <div class="map-head">
        <el-radio-group v-model="mapLayerMode" size="small" @change="(m: 'vec'|'img') => mapCtrl?.setBaseLayer(m)">
          <el-radio-button value="vec">天地图矢量</el-radio-button>
          <el-radio-button value="img">天地图影像</el-radio-button>
        </el-radio-group>

        <div v-if="points.length > 0" class="playback-controls">
          <el-button size="small" type="primary" @click="togglePlay">
            {{ playing ? '暂停回放' : '开始回放' }}
          </el-button>
          <el-button size="small" @click="resetPlay">重置</el-button>
          <el-select v-model="playSpeed" size="small" style="width: 82px">
            <el-option :value="1" label="1x" />
            <el-option :value="2" label="2x" />
            <el-option :value="5" label="5x" />
            <el-option :value="10" label="10x" />
          </el-select>
          <el-slider
            v-model="playIndex"
            :min="0"
            :max="Math.max(0, points.length - 1)"
            style="width: 240px; margin: 0 12px"
            @input="onScrub"
          />
          <span v-if="currentPoint" class="play-info">
            {{ new Date(currentPoint.gps_time).toLocaleString() }} · {{ currentPoint.speed.toFixed(1) }} km/h
          </span>
        </div>
      </div>

      <div ref="mapEl" class="traj-map"></div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import L from 'leaflet'
import { ElMessage } from 'element-plus'
import http from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { createTiandituMap, createVehicleDivIcon, type TiandituMapController } from '@/composables/useTiandituMap'
import type { DeviceSnapshot, TrajectoryPoint, TrajectoryResult } from '@/types'

const route = useRoute()
const auth = useAuthStore()

const mapEl = ref<HTMLElement | null>(null)
let mapCtrl: TiandituMapController | null = null
let overlayGroup: L.LayerGroup | null = null
let playMarker: L.Marker | null = null

const mapLayerMode = ref<'vec' | 'img'>('vec')
const deviceList = ref<DeviceSnapshot[]>([])
const selectedPhone = ref('')
const now = new Date()
const dayAgo = new Date(now.getTime() - 24 * 3600 * 1000)
const fmt = (d: Date) =>
  `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}:${String(d.getSeconds()).padStart(2, '0')}`

const dateRange = ref<[string, string]>([fmt(dayAgo), fmt(now)])
const maxPoints = ref(2000)
const loading = ref(false)
const result = ref<TrajectoryResult | null>(null)

const playing = ref(false)
const playSpeed = ref(2)
const playIndex = ref(0)
let playTimer: number | null = null

const points = computed(() => result.value?.points || [])
const currentPoint = computed<TrajectoryPoint | null>(() => points.value[playIndex.value] || null)

function formatDuration(sec: number) {
  if (!sec || sec <= 0) return '0s'
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  return h > 0 ? `${h}h ${m}m` : m > 0 ? `${m}m ${s}s` : `${s}s`
}

async function queryTrajectory() {
  if (!selectedPhone.value) {
    ElMessage.warning('请选择需要查询的设备')
    return
  }
  stopTimer()
  loading.value = true
  try {
    const params: Record<string, any> = {
      max_points: maxPoints.value,
      min_stop_sec: 180,
    }
    if (dateRange.value?.length === 2) {
      params.start = dateRange.value[0]
      params.end = dateRange.value[1]
    }
    const data = (await http.get(`/devices/${selectedPhone.value}/trajectory`, { params })) as TrajectoryResult
    result.value = data
    playIndex.value = 0
    renderTrajectory()
    if (data.points.length === 0) {
      ElMessage.info('该时间段内暂无轨迹数据')
    }
  } finally {
    loading.value = false
  }
}

function renderTrajectory() {
  if (!mapCtrl) return
  if (overlayGroup) {
    mapCtrl.map.removeLayer(overlayGroup)
  }
  overlayGroup = L.layerGroup().addTo(mapCtrl.map)
  playMarker = null

  const pts = points.value
  if (pts.length === 0) return

  const latlngs: L.LatLngExpression[] = pts.map((p) => [p.lat, p.lng])
  const poly = L.polyline(latlngs, { color: '#2563eb', weight: 4, opacity: 0.9 }).addTo(overlayGroup)

  // Start & End markers
  L.circleMarker(latlngs[0], { radius: 7, color: '#16a34a', fillColor: '#22c55e', fillOpacity: 1 })
    .bindTooltip('起点')
    .addTo(overlayGroup)
  L.circleMarker(latlngs[latlngs.length - 1], { radius: 7, color: '#dc2626', fillColor: '#ef4444', fillOpacity: 1 })
    .bindTooltip('终点')
    .addTo(overlayGroup)

  // Stop points
  for (const st of result.value?.stops || []) {
    L.circleMarker([st.lat, st.lng], { radius: 6, color: '#d97706', fillColor: '#f59e0b', fillOpacity: 0.9 })
      .bindPopup(`<b>停留点</b><br/>时长: ${formatDuration(st.duration_sec)}<br/>${new Date(st.start_time).toLocaleString()}`)
      .addTo(overlayGroup)
  }

  // Alarm points
  for (const p of pts) {
    if (p.alarm_sign > 0) {
      L.circleMarker([p.lat, p.lng], { radius: 5, color: '#991b1b', fillColor: '#ef4444', fillOpacity: 0.9 })
        .bindPopup(`<b>告警点</b><br/>标志: ${p.alarm_sign}<br/>速度: ${p.speed} km/h<br/>${new Date(p.gps_time).toLocaleString()}`)
        .addTo(overlayGroup)
    }
  }

  // Playback marker
  const first = pts[0]
  playMarker = L.marker([first.lat, first.lng], {
    icon: createVehicleDivIcon(selectedPhone.value, true, first.alarm_sign > 0, first.direction),
  }).addTo(overlayGroup)

  mapCtrl.map.fitBounds(poly.getBounds(), { padding: [40, 40], maxZoom: 16 })
}

function updatePlayMarker(idx: number) {
  const pt = points.value[idx]
  if (!pt || !playMarker) return
  playMarker.setLatLng([pt.lat, pt.lng])
  playMarker.setIcon(createVehicleDivIcon(selectedPhone.value, true, pt.alarm_sign > 0, pt.direction))
}

function onScrub(val: number | number[]) {
  const idx = Array.isArray(val) ? val[0] : val
  updatePlayMarker(idx)
}

function stopTimer() {
  playing.value = false
  if (playTimer) {
    clearInterval(playTimer)
    playTimer = null
  }
}

function togglePlay() {
  if (playing.value) {
    stopTimer()
    return
  }
  if (points.value.length === 0) return
  if (playIndex.value >= points.value.length - 1) {
    playIndex.value = 0
  }
  playing.value = true
  playTimer = window.setInterval(() => {
    if (playIndex.value >= points.value.length - 1) {
      stopTimer()
      return
    }
    playIndex.value++
    updatePlayMarker(playIndex.value)
  }, Math.max(40, Math.round(400 / playSpeed.value)))
}

function resetPlay() {
  stopTimer()
  playIndex.value = 0
  updatePlayMarker(0)
}

onMounted(async () => {
  await auth.fetchPublicConfig()
  if (mapEl.value) {
    mapCtrl = createTiandituMap(mapEl.value, auth.mapConfig.tianditu_token)
  }
  const rt: any = await http.get('/realtime/devices')
  deviceList.value = rt?.items || []
  const qPhone = (route.query.phone as string) || ''
  if (qPhone) {
    selectedPhone.value = qPhone
    await queryTrajectory()
  } else if (deviceList.value.length > 0) {
    selectedPhone.value = deviceList.value[0].phone
  }
})

onBeforeUnmount(() => {
  stopTimer()
  mapCtrl?.destroy()
})
</script>

<style scoped>
.traj-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - 84px);
}
.filter-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}
.hint {
  font-size: 12px;
  color: #64748b;
}
.kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 12px;
}
.kpi-card .k-label {
  font-size: 12px;
  color: #64748b;
}
.kpi-card .k-val {
  margin-top: 4px;
  font-size: 20px;
  font-weight: 700;
  color: #0f172a;
}
.kpi-card .k-val span {
  font-size: 12px;
  font-weight: 400;
  color: #64748b;
}
.map-box {
  flex: 1;
  display: flex;
  flex-direction: column;
  padding: 10px;
}
.map-head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
}
.playback-controls {
  display: flex;
  align-items: center;
  gap: 8px;
}
.play-info {
  font-size: 12px;
  color: #334155;
}
.traj-map {
  flex: 1;
  min-height: 360px;
  border-radius: 8px;
  overflow: hidden;
}
</style>
