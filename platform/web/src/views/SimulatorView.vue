<template>
  <div class="sim-page">
    <!-- Top Header & Controls -->
    <div class="page-card">
      <div class="list-head">
        <div>
          <span class="card-title">模拟终端管理（真实 TCP 注册 / 鉴权 / 循环坐标上报）</span>
          <span class="sub-stat">共 {{ sims.length }} 台，运行中 {{ runningCount }} 台</span>
        </div>
        <div class="head-actions">
          <el-button type="primary" @click="openCreate">+ 添加模拟设备</el-button>
          <el-button
            type="success"
            plain
            :disabled="sims.length === 0 || runningCount === sims.length"
            @click="startAll"
          >
            全部启动
          </el-button>
          <el-button type="danger" plain :disabled="runningCount === 0" @click="stopAll">全部停止</el-button>
          <el-button @click="loadSims">刷新</el-button>
        </div>
      </div>

      <el-table :data="sims" border stripe style="margin-top: 12px">
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.running ? 'success' : 'info'" size="small" effect="dark">
              {{ row.running ? '运行中' : '已停止' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="phone" label="终端编号" width="135" />
        <el-table-column prop="plate_no" label="设备名称" min-width="120" show-overflow-tooltip />
        <el-table-column label="模拟路线 / 循环方式" width="185">
          <template #default="{ row }">
            <div class="route-cell">
              <el-tag size="small" :type="row.route_preset === 'custom' ? 'warning' : 'primary'" effect="plain">
                {{ formatRouteTag(row) }}
              </el-tag>
              <span class="route-sub">
                {{ row.interpolate_steps <= 1 ? '逐点循环' : `${row.interpolate_steps}x 平滑插值` }}
              </span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="周期 / 速度" width="150">
          <template #default="{ row }">
            <span>{{ row.interval_ms }}ms · {{ row.speed_kmh }} km/h</span>
            <el-tag v-if="row.trigger_alarm" size="small" type="danger" effect="plain" style="margin-left: 4px">
              告警
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="循环进度 / 发包" width="165">
          <template #default="{ row }">
            <template v-if="row.running">
              <span>第 {{ row.current_index }}/{{ row.total_points }} 点</span>
              <div class="sub-cell">已发 {{ row.sent_packets }} 包 · 第 {{ (row.loop_count || 0) + 1 }} 轮</div>
            </template>
            <span v-else class="sub-cell">配置共 {{ row.total_points || 0 }} 个点位</span>
          </template>
        </el-table-column>
        <el-table-column label="当前 WGS-84 坐标" width="195">
          <template #default="{ row }">
            {{ (row.last_lng || 0).toFixed(6) }}, {{ (row.last_lat || 0).toFixed(6) }}
          </template>
        </el-table-column>
        <el-table-column prop="last_text_msg" label="最近收到平台文本(0x8300)" min-width="150" show-overflow-tooltip />
        <el-table-column label="操作" width="190" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="!row.running && row.id > 0"
              link
              type="success"
              size="small"
              @click="startOne(row.id, row.phone)"
            >
              启动
            </el-button>
            <el-button
              v-else-if="row.running"
              link
              type="danger"
              size="small"
              @click="stopOne(row)"
            >
              停止
            </el-button>
            <el-button link type="primary" size="small" @click="openEdit(row)">编辑</el-button>
            <el-popconfirm v-if="row.id > 0" title="删除该模拟设备配置？" @confirm="removeDevice(row.id)">
              <template #reference>
                <el-button link type="danger" size="small">删除</el-button>
              </template>
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </div>
  </div>

  <!-- Create / Edit Simulator Device + Waypoints Dialog -->
  <el-dialog
    v-model="dialogVisible"
    :title="editingId ? '编辑模拟设备与循环坐标' : '添加模拟设备与循环坐标'"
    width="1100px"
    top="4vh"
    destroy-on-close
    @opened="onDialogOpened"
    @closed="onDialogClosed"
  >
    <div class="editor-grid">
      <!-- Left: Form & Coordinates -->
      <div class="editor-left">
        <el-form :model="form" label-width="88px" size="small">
          <div class="form-row-2">
            <el-form-item label="终端编号">
              <el-input v-model="form.phone" placeholder="如 13800138001" />
            </el-form-item>
            <el-form-item label="设备名称">
              <el-input v-model="form.plate_no" placeholder="如 驭浪-SIM001" />
            </el-form-item>
          </div>
          <div class="form-row-2">
            <el-form-item label="上报周期">
              <el-input-number v-model="form.interval_ms" :min="200" :max="60000" :step="500" style="width: 100%" />
            </el-form-item>
            <el-form-item label="模拟速度">
              <el-input-number v-model="form.speed_kmh" :min="1" :max="200" :step="5" style="width: 100%" />
            </el-form-item>
          </div>
          <div class="form-row-2">
            <el-form-item label="推送步进">
              <el-select v-model="form.interpolate_steps" style="width: 100%">
                <el-option label="逐点精确循环 (1x)" :value="1" />
                <el-option label="段内平滑插值 (5x)" :value="5" />
                <el-option label="段内平滑插值 (8x)" :value="8" />
              </el-select>
            </el-form-item>
            <el-form-item label="周期告警">
              <el-switch v-model="form.trigger_alarm" active-text="超速测试" />
            </el-form-item>
          </div>
          <el-form-item label="备注">
            <el-input v-model="form.remark" placeholder="可选备注，例如：围栏进出压测" />
          </el-form-item>
        </el-form>

        <div class="preset-bar">
          <span class="preset-label">快速载入：</span>
          <el-button size="small" @click="applyPreset('beijing')">北京二环</el-button>
          <el-button size="small" @click="applyPreset('shenzhen')">深圳福田</el-button>
          <el-button size="small" @click="applyPreset('shanghai')">上海外滩</el-button>
          <el-button size="small" type="danger" plain @click="clearWaypoints">清空点位</el-button>
        </div>

        <el-tabs v-model="coordTab" class="coord-tabs">
          <el-tab-pane :label="`坐标列表 (${editorWaypoints.length} 点循环)`" name="list">
            <div class="wp-list-actions">
              <el-button size="small" :disabled="editorWaypoints.length < 2" @click="closeLoop">
                首尾闭合
              </el-button>
              <el-button size="small" :disabled="editorWaypoints.length < 2" @click="reverseWaypoints">
                反转顺序
              </el-button>
              <el-button size="small" @click="addManualPoint">+ 手动加点</el-button>
            </div>
            <el-table :data="editorWaypoints" size="small" border max-height="250">
              <el-table-column label="#" width="42" align="center">
                <template #default="{ $index }">{{ $index + 1 }}</template>
              </el-table-column>
              <el-table-column label="经度 (Lng)" min-width="125">
                <template #default="{ row }">
                  <el-input-number
                    v-model="row.lng"
                    :precision="6"
                    :step="0.0005"
                    :min="-180"
                    :max="180"
                    :controls="false"
                    size="small"
                    style="width: 100%"
                    @change="syncMapFromWaypoints"
                  />
                </template>
              </el-table-column>
              <el-table-column label="纬度 (Lat)" min-width="125">
                <template #default="{ row }">
                  <el-input-number
                    v-model="row.lat"
                    :precision="6"
                    :step="0.0005"
                    :min="-90"
                    :max="90"
                    :controls="false"
                    size="small"
                    style="width: 100%"
                    @change="syncMapFromWaypoints"
                  />
                </template>
              </el-table-column>
              <el-table-column label="操作" width="110" align="center">
                <template #default="{ $index }">
                  <el-button link size="small" :disabled="$index === 0" @click="moveWaypoint($index, -1)">上</el-button>
                  <el-button
                    link
                    size="small"
                    :disabled="$index === editorWaypoints.length - 1"
                    @click="moveWaypoint($index, 1)"
                  >
                    下
                  </el-button>
                  <el-button link type="danger" size="small" @click="removeWaypoint($index)">删</el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="文本批量导入" name="import">
            <div class="import-tip">
              支持每行 `经度,纬度`、分号分隔、JSON 数组（`[[lng,lat]]` / `[{lng,lat}]`）或 GeoJSON 粘贴导入
            </div>
            <el-input
              v-model="importText"
              type="textarea"
              :rows="7"
              placeholder="示例：&#10;119.974000,31.811000&#10;119.981500,31.815200&#10;119.978200,31.808400"
            />
            <div class="import-actions">
              <el-checkbox v-model="swapLatLng" size="small">输入顺序为 `纬度,经度`</el-checkbox>
              <div class="import-btns">
                <el-button size="small" @click="exportToImportText">导出当前</el-button>
                <el-button size="small" type="primary" plain @click="applyTextImport('append')">追加导入</el-button>
                <el-button size="small" type="primary" @click="applyTextImport('replace')">覆盖导入</el-button>
              </div>
            </div>
          </el-tab-pane>
        </el-tabs>
      </div>

      <!-- Right: Interactive Map Picker -->
      <div class="editor-right">
        <div class="picker-toolbar">
          <div class="picker-toolbar-left">
            <el-select
              v-model="jumpRealPhone"
              filterable
              clearable
              size="small"
              placeholder="跳转到真实设备附近选点"
              style="width: 215px"
              @change="onJumpRealDevice"
            >
              <el-option
                v-for="d in realDevices"
                :key="d.phone"
                :label="`${d.plate_no || d.alias || d.phone} (${d.phone})`"
                :value="d.phone"
              />
            </el-select>
            <el-button size="small" :disabled="editorWaypoints.length === 0" @click="undoWaypoint">撤销上点</el-button>
            <el-button size="small" :disabled="editorWaypoints.length === 0" @click="fitRouteOnMap">居中路线</el-button>
          </div>
          <el-radio-group v-model="mapLayerMode" size="small" @change="onPickerLayerChange">
            <el-radio-button value="vec">矢量</el-radio-button>
            <el-radio-button value="img">影像</el-radio-button>
          </el-radio-group>
        </div>

        <div class="picker-hint">
          左键点击地图依次添加循环点 · 拖拽序号标点微调坐标 · 右键标点删除（橙色虚线表示末点回到首点闭环）
        </div>

        <div ref="pickerMapEl" class="picker-map"></div>
      </div>
    </div>

    <template #footer>
      <el-button @click="dialogVisible = false">取消</el-button>
      <el-button :loading="saving" @click="saveProfile(false)">仅保存配置</el-button>
      <el-button type="primary" :loading="saving" @click="saveProfile(true)">保存并启动</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import L from 'leaflet'
import { ElMessage } from 'element-plus'
import http from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { createTiandituMap, type TiandituMapController } from '@/composables/useTiandituMap'
import { formatWaypointsText, parseWaypointsText, PRESET_ROUTES, type SimWaypoint } from '@/utils/coordParser'
import type { DeviceSnapshot } from '@/types'

interface SimulatorDeviceItem {
  id: number
  phone: string
  plate_no: string
  route_preset: string
  waypoints: SimWaypoint[]
  interpolate_steps: number
  interval_ms: number
  speed_kmh: number
  trigger_alarm: boolean
  remark: string
  running: boolean
  sent_packets: number
  current_index: number
  total_points: number
  loop_count: number
  last_lng: number
  last_lat: number
  last_text_msg?: string
}

const PRESET_NAMES: Record<string, string> = {
  beijing: '北京二环',
  shenzhen: '深圳福田',
  shanghai: '上海外滩',
}

const auth = useAuthStore()
const sims = ref<SimulatorDeviceItem[]>([])
const realDevices = ref<DeviceSnapshot[]>([])

const dialogVisible = ref(false)
const editingId = ref<number | null>(null)
const saving = ref(false)
const coordTab = ref<'list' | 'import'>('list')
const importText = ref('')
const swapLatLng = ref(false)
const jumpRealPhone = ref('')
const mapLayerMode = ref<'vec' | 'img'>('vec')

const form = reactive({
  phone: '',
  plate_no: '',
  route_preset: 'custom',
  interpolate_steps: 1,
  interval_ms: 2000,
  speed_kmh: 48,
  trigger_alarm: false,
  remark: '',
})
const editorWaypoints = ref<SimWaypoint[]>([])

const pickerMapEl = ref<HTMLElement | null>(null)
let pickerMapCtrl: TiandituMapController | null = null
let pickerLayerGroup: L.LayerGroup | null = null
let pollTimer: number | null = null

const runningCount = computed(() => sims.value.filter((s) => s.running).length)

function formatRouteTag(row: SimulatorDeviceItem): string {
  const cnt = row.waypoints?.length || 0
  if (row.route_preset && row.route_preset !== 'custom' && PRESET_NAMES[row.route_preset] && cnt === 0) {
    return `${PRESET_NAMES[row.route_preset]} (${row.total_points || 0}点)`
  }
  const base = PRESET_NAMES[row.route_preset] || '自定义路线'
  return `${base} (${cnt || row.total_points || 0}点)`
}

function nextDefaultPhone(): string {
  const used = new Set(sims.value.map((s) => s.phone))
  for (let i = 1; i <= 999; i++) {
    const candidate = `13800138${String(i).padStart(3, '0')}`
    if (!used.has(candidate)) return candidate
  }
  return `1380013${Date.now().toString().slice(-4)}`
}

async function loadSims() {
  sims.value = ((await http.get('/simulator')) as SimulatorDeviceItem[]) || []
}

async function loadRealDevices() {
  const data = (await http.get('/realtime/devices')) as any
  realDevices.value = data?.items || []
}

function openCreate() {
  editingId.value = null
  const phone = nextDefaultPhone()
  const idx = sims.value.length + 1
  Object.assign(form, {
    phone,
    plate_no: `驭浪-SIM${String(idx).padStart(3, '0')}`,
    route_preset: 'custom',
    interpolate_steps: 1,
    interval_ms: 2000,
    speed_kmh: 48,
    trigger_alarm: false,
    remark: '',
  })
  const located =
    realDevices.value.find((d) => d.online && d.last_lng != null && d.last_lat != null && !(d.last_lng === 0 && d.last_lat === 0)) ||
    realDevices.value.find((d) => d.last_lng != null && d.last_lat != null && !(d.last_lng === 0 && d.last_lat === 0))
  if (located && located.last_lng != null && located.last_lat != null) {
    const lng = Number(located.last_lng.toFixed(6))
    const lat = Number(located.last_lat.toFixed(6))
    editorWaypoints.value = [
      { lng, lat },
      { lng: Number((lng + 0.004).toFixed(6)), lat: Number((lat + 0.002).toFixed(6)) },
      { lng: Number((lng + 0.002).toFixed(6)), lat: Number((lat - 0.003).toFixed(6)) },
    ]
    jumpRealPhone.value = located.phone
  } else {
    editorWaypoints.value = PRESET_ROUTES.beijing.map((p) => ({ ...p }))
    form.route_preset = 'beijing'
    jumpRealPhone.value = ''
  }
  coordTab.value = 'list'
  importText.value = formatWaypointsText(editorWaypoints.value)
  dialogVisible.value = true
}

function openEdit(row: SimulatorDeviceItem) {
  editingId.value = row.id > 0 ? row.id : null
  Object.assign(form, {
    phone: row.phone,
    plate_no: row.plate_no,
    route_preset: row.route_preset || 'custom',
    interpolate_steps: row.interpolate_steps || 1,
    interval_ms: row.interval_ms || 2000,
    speed_kmh: row.speed_kmh || 48,
    trigger_alarm: Boolean(row.trigger_alarm),
    remark: row.remark || '',
  })
  if (row.waypoints && row.waypoints.length > 0) {
    editorWaypoints.value = row.waypoints.map((p) => ({ ...p }))
  } else if (row.route_preset && row.route_preset in PRESET_ROUTES) {
    editorWaypoints.value = PRESET_ROUTES[row.route_preset as keyof typeof PRESET_ROUTES].map((p) => ({ ...p }))
  } else if (row.last_lng || row.last_lat) {
    editorWaypoints.value = [{ lng: row.last_lng, lat: row.last_lat }]
  } else {
    editorWaypoints.value = []
  }
  coordTab.value = 'list'
  importText.value = formatWaypointsText(editorWaypoints.value)
  jumpRealPhone.value = ''
  dialogVisible.value = true
}

function applyPreset(name: 'beijing' | 'shenzhen' | 'shanghai') {
  form.route_preset = name
  editorWaypoints.value = PRESET_ROUTES[name].map((p) => ({ ...p }))
  importText.value = formatWaypointsText(editorWaypoints.value)
  syncMapFromWaypoints(true)
}

function clearWaypoints() {
  form.route_preset = 'custom'
  editorWaypoints.value = []
  syncMapFromWaypoints(false)
}

function closeLoop() {
  if (editorWaypoints.value.length < 2) return
  const first = editorWaypoints.value[0]
  const last = editorWaypoints.value[editorWaypoints.value.length - 1]
  if (Math.abs(first.lng - last.lng) < 1e-6 && Math.abs(first.lat - last.lat) < 1e-6) {
    ElMessage.info('当前路线已首尾闭合')
    return
  }
  form.route_preset = 'custom'
  editorWaypoints.value.push({ lng: first.lng, lat: first.lat })
  syncMapFromWaypoints(false)
}

function reverseWaypoints() {
  form.route_preset = 'custom'
  editorWaypoints.value = [...editorWaypoints.value].reverse()
  syncMapFromWaypoints(false)
}

function addManualPoint() {
  form.route_preset = 'custom'
  const last = editorWaypoints.value[editorWaypoints.value.length - 1]
  if (last) {
    editorWaypoints.value.push({
      lng: Number((last.lng + 0.002).toFixed(6)),
      lat: Number((last.lat + 0.001).toFixed(6)),
    })
  } else if (pickerMapCtrl) {
    const c = pickerMapCtrl.map.getCenter()
    editorWaypoints.value.push({ lng: Number(c.lng.toFixed(6)), lat: Number(c.lat.toFixed(6)) })
  } else {
    editorWaypoints.value.push({ lng: 116.397451, lat: 39.908722 })
  }
  syncMapFromWaypoints(false)
}

function moveWaypoint(index: number, delta: -1 | 1) {
  const target = index + delta
  if (target < 0 || target >= editorWaypoints.value.length) return
  const arr = [...editorWaypoints.value]
  ;[arr[index], arr[target]] = [arr[target], arr[index]]
  form.route_preset = 'custom'
  editorWaypoints.value = arr
  syncMapFromWaypoints(false)
}

function removeWaypoint(index: number) {
  form.route_preset = 'custom'
  editorWaypoints.value.splice(index, 1)
  syncMapFromWaypoints(false)
}

function undoWaypoint() {
  if (editorWaypoints.value.length === 0) return
  form.route_preset = 'custom'
  editorWaypoints.value.pop()
  syncMapFromWaypoints(false)
}

function exportToImportText() {
  importText.value = formatWaypointsText(editorWaypoints.value)
  ElMessage.success(`已导出 ${editorWaypoints.value.length} 个点位到文本区`)
}

function applyTextImport(mode: 'replace' | 'append') {
  const { points, errors } = parseWaypointsText(importText.value, swapLatLng.value)
  if (points.length === 0) {
    ElMessage.warning(errors[0] || '未能识别出有效经纬度坐标')
    return
  }
  form.route_preset = 'custom'
  if (mode === 'replace') {
    editorWaypoints.value = points
  } else {
    editorWaypoints.value = [...editorWaypoints.value, ...points]
  }
  coordTab.value = 'list'
  syncMapFromWaypoints(true)
  if (errors.length > 0) {
    ElMessage.warning(`已导入 ${points.length} 个点位，忽略 ${errors.length} 行无效格式`)
  } else {
    ElMessage.success(`成功导入 ${points.length} 个循环坐标点`)
  }
}

function createOrderPinIcon(num: number): L.DivIcon {
  return L.divIcon({
    className: 'sim-order-pin',
    iconSize: [24, 24],
    iconAnchor: [12, 12],
    html: `<div class="sim-pin-badge">${num}</div>`,
  })
}

function syncMapFromWaypoints(fit = false) {
  if (!pickerMapCtrl) return
  if (pickerLayerGroup) {
    pickerMapCtrl.map.removeLayer(pickerLayerGroup)
    pickerLayerGroup = null
  }
  pickerLayerGroup = L.layerGroup().addTo(pickerMapCtrl.map)

  const pts = editorWaypoints.value
  if (pts.length === 0) return

  const latlngs = pts.map((p) => L.latLng(p.lat, p.lng))
  if (latlngs.length >= 2) {
    L.polyline(latlngs, { color: '#2563eb', weight: 3, opacity: 0.9 }).addTo(pickerLayerGroup)
    const first = latlngs[0]
    const last = latlngs[latlngs.length - 1]
    if (first.lat !== last.lat || first.lng !== last.lng) {
      L.polyline([last, first], {
        color: '#f97316',
        weight: 2,
        dashArray: '6, 6',
        opacity: 0.85,
      }).addTo(pickerLayerGroup)
    }
  }

  pts.forEach((p, idx) => {
    const marker = L.marker([p.lat, p.lng], {
      icon: createOrderPinIcon(idx + 1),
      draggable: true,
    })
    marker.bindTooltip(`#${idx + 1}: ${p.lng.toFixed(6)}, ${p.lat.toFixed(6)}（可拖拽，右键删除）`)
    marker.on('dragend', () => {
      const ll = marker.getLatLng()
      form.route_preset = 'custom'
      editorWaypoints.value[idx] = {
        lng: Number(ll.lng.toFixed(6)),
        lat: Number(ll.lat.toFixed(6)),
      }
      syncMapFromWaypoints(false)
    })
    marker.on('contextmenu', (ev: L.LeafletMouseEvent) => {
      L.DomEvent.stopPropagation(ev)
      removeWaypoint(idx)
    })
    marker.addTo(pickerLayerGroup!)
  })

  if (fit) {
    fitRouteOnMap()
  }
}

function fitRouteOnMap() {
  if (!pickerMapCtrl || editorWaypoints.value.length === 0) return
  if (editorWaypoints.value.length === 1) {
    const p = editorWaypoints.value[0]
    pickerMapCtrl.map.setView([p.lat, p.lng], 15)
    return
  }
  const bounds = L.latLngBounds(editorWaypoints.value.map((p) => [p.lat, p.lng] as [number, number]))
  pickerMapCtrl.map.fitBounds(bounds, { padding: [36, 36], maxZoom: 16 })
}

function onJumpRealDevice(phone: string) {
  if (!phone || !pickerMapCtrl) return
  const d = realDevices.value.find((item) => item.phone === phone)
  if (!d || d.last_lng == null || d.last_lat == null || (d.last_lng === 0 && d.last_lat === 0)) {
    ElMessage.warning('该设备暂无有效定位坐标')
    return
  }
  pickerMapCtrl.map.setView([d.last_lat, d.last_lng], 15)
}

function onPickerLayerChange(mode: 'vec' | 'img') {
  pickerMapCtrl?.setBaseLayer(mode)
}

async function onDialogOpened() {
  await auth.fetchPublicConfig()
  await nextTick()
  if (!pickerMapEl.value) return
  if (pickerMapCtrl) {
    pickerMapCtrl.destroy()
    pickerMapCtrl = null
  }
  pickerMapCtrl = createTiandituMap(pickerMapEl.value, auth.mapConfig.tianditu_token)
  if (mapLayerMode.value === 'img') {
    pickerMapCtrl.setBaseLayer('img')
  }
  pickerMapCtrl.map.on('click', (e: L.LeafletMouseEvent) => {
    form.route_preset = 'custom'
    editorWaypoints.value.push({
      lng: Number(e.latlng.lng.toFixed(6)),
      lat: Number(e.latlng.lat.toFixed(6)),
    })
    syncMapFromWaypoints(false)
  })
  pickerMapCtrl.map.invalidateSize()
  syncMapFromWaypoints(editorWaypoints.value.length > 0)
}

function onDialogClosed() {
  pickerLayerGroup = null
  if (pickerMapCtrl) {
    pickerMapCtrl.destroy()
    pickerMapCtrl = null
  }
}

async function saveProfile(autoStart: boolean) {
  if (!form.phone.trim()) {
    ElMessage.warning('请填写终端编号')
    return
  }
  if (editorWaypoints.value.length === 0) {
    ElMessage.warning('请至少导入或在地图上点选 1 个模拟坐标点')
    return
  }
  saving.value = true
  try {
    const payload = {
      phone: form.phone.trim(),
      plate_no: form.plate_no.trim(),
      route_preset: form.route_preset || 'custom',
      waypoints: editorWaypoints.value,
      interpolate_steps: form.interpolate_steps,
      interval_ms: form.interval_ms,
      speed_kmh: form.speed_kmh,
      trigger_alarm: form.trigger_alarm,
      remark: form.remark.trim(),
      auto_start: autoStart,
    }
    if (editingId.value) {
      await http.put(`/simulator/devices/${editingId.value}`, payload)
      ElMessage.success(autoStart ? '已保存并重启模拟推送' : '模拟设备配置已保存')
    } else {
      await http.post('/simulator/devices', payload)
      ElMessage.success(autoStart ? '模拟设备已添加并启动' : '模拟设备已添加')
    }
    dialogVisible.value = false
    await loadSims()
  } finally {
    saving.value = false
  }
}

async function startOne(id: number, phone: string) {
  await http.post(`/simulator/devices/${id}/start`)
  ElMessage.success(`模拟设备 ${phone} 已启动循环推送`)
  await loadSims()
}

async function stopOne(row: SimulatorDeviceItem) {
  if (row.id > 0) {
    await http.post(`/simulator/devices/${row.id}/stop`)
  } else {
    await http.post('/simulator/stop', { phone: row.phone })
  }
  ElMessage.success(`已停止 ${row.phone}`)
  await loadSims()
}

async function removeDevice(id: number) {
  await http.delete(`/simulator/devices/${id}`)
  ElMessage.success('模拟设备已删除')
  await loadSims()
}

async function startAll() {
  const res: any = await http.post('/simulator/start-all')
  ElMessage.success(`已批量启动 ${res?.started ?? 0} 台模拟设备`)
  await loadSims()
}

async function stopAll() {
  await http.post('/simulator/stop', { all: true })
  ElMessage.success('已停止全部模拟终端')
  await loadSims()
}

onMounted(async () => {
  await Promise.all([loadSims(), loadRealDevices()])
  pollTimer = window.setInterval(loadSims, 3000)
})

onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
  onDialogClosed()
})
</script>

<style scoped>
.sim-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.list-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
.card-title {
  font-weight: 600;
  font-size: 15px;
}
.sub-stat {
  margin-left: 10px;
  font-size: 12px;
  color: #64748b;
}
.head-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.route-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.route-sub,
.sub-cell {
  font-size: 11px;
  color: #64748b;
}
.editor-grid {
  display: grid;
  grid-template-columns: 440px 1fr;
  gap: 14px;
  min-height: 540px;
}
.editor-left {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}
.form-row-2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}
.preset-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding: 6px 10px;
  background: #f8fafc;
  border-radius: 6px;
}
.preset-label {
  font-size: 12px;
  color: #475569;
}
.coord-tabs {
  flex: 1;
}
.wp-list-actions {
  display: flex;
  gap: 6px;
  margin-bottom: 8px;
}
.import-tip {
  font-size: 12px;
  color: #64748b;
  margin-bottom: 6px;
}
.import-actions {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
}
.import-btns {
  display: flex;
  gap: 6px;
}
.editor-right {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}
.picker-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.picker-toolbar-left {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.picker-hint {
  font-size: 12px;
  color: #475569;
  background: #eff6ff;
  border: 1px solid #bfdbfe;
  border-radius: 6px;
  padding: 6px 10px;
}
.picker-map {
  flex: 1;
  min-height: 450px;
  border-radius: 8px;
  border: 1px solid #e2e8f0;
  overflow: hidden;
  cursor: crosshair;
}
:deep(.sim-pin-badge) {
  width: 24px;
  height: 24px;
  border-radius: 50%;
  background: #2563eb;
  color: #fff;
  border: 2px solid #fff;
  font-size: 11px;
  font-weight: 700;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 2px 6px rgba(37, 99, 235, 0.45);
}
</style>
