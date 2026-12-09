<template>
  <div class="gf-wrap">
    <!-- Left List -->
    <div class="gf-list page-card">
      <div class="gf-head">
        <span>电子围栏列表</span>
        <el-button size="small" type="primary" plain @click="refreshAll">刷新</el-button>
      </div>
      <el-alert
        v-if="auth.hasPerm('geofence:write')"
        title="先选择设备跳转定位，再绘制或点击列表「调形」进行顶点微调与中心点拖拽旋转"
        type="info"
        :closable="false"
        style="margin-bottom: 10px"
      />
      <el-table :data="fences" size="small" border style="width: 100%" @row-click="focusFence">
        <el-table-column prop="name" label="名称" min-width="88" show-overflow-tooltip />
        <el-table-column label="类型" width="58">
          <template #default="{ row }">{{ row.fence_type === 'circle' ? '圆形' : '多边形' }}</template>
        </el-table-column>
        <el-table-column label="规则" width="52">
          <template #default="{ row }">
            {{ row.rule_type === 'enter' ? '进' : row.rule_type === 'exit' ? '出' : '进出' }}
          </template>
        </el-table-column>
        <el-table-column label="启用" width="48">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '开' : '关' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="136" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="auth.hasPerm('geofence:write')"
              link
              type="warning"
              size="small"
              @click.stop="startEditGeometry(row)"
            >
              调形
            </el-button>
            <el-button v-if="auth.hasPerm('geofence:write')" link type="primary" size="small" @click.stop="openEdit(row)">编辑</el-button>
            <el-popconfirm v-if="auth.hasPerm('geofence:write')" title="删除该围栏？" @confirm="removeFence(row.id)">
              <template #reference>
                <el-button link type="danger" size="small" @click.stop>删除</el-button>
              </template>
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- Right Map -->
    <div class="gf-map-box page-card">
      <div class="gf-toolbar">
        <div class="gf-toolbar-left">
          <el-select
            v-model="selectedJumpPhone"
            filterable
            clearable
            size="small"
            placeholder="选择设备快速跳转当前位置"
            style="width: 240px"
            @change="onSelectJumpDevice"
          >
            <el-option
              v-for="d in deviceList"
              :key="d.phone"
              :label="`${d.plate_no || d.alias || d.phone} (${d.phone})`"
              :value="d.phone"
            >
              <div class="dev-opt">
                <span>{{ d.plate_no || d.alias || d.phone }} ({{ d.phone }})</span>
                <el-tag
                  size="small"
                  :type="!hasValidCoords(d) ? 'info' : d.online ? 'success' : 'warning'"
                  effect="plain"
                >
                  {{ !hasValidCoords(d) ? '无定位' : d.online ? '在线' : '离线' }}
                </el-tag>
              </div>
            </el-option>
          </el-select>

          <el-button
            size="small"
            :disabled="!selectedJumpDevice || !hasValidCoords(selectedJumpDevice)"
            @click="jumpToDevice(selectedJumpPhone)"
          >
            重新定位
          </el-button>

          <el-button-group v-if="auth.hasPerm('geofence:write')" size="small">
            <el-button :type="drawShape === 'Circle' ? 'primary' : 'default'" @click="toggleDraw('Circle')">
              画圆形
            </el-button>
            <el-button :type="drawShape === 'Polygon' ? 'primary' : 'default'" @click="toggleDraw('Polygon')">
              画多边形
            </el-button>
            <el-button :type="drawShape === 'Rectangle' ? 'primary' : 'default'" @click="toggleDraw('Rectangle')">
              画矩形
            </el-button>
          </el-button-group>
        </div>

        <div class="gf-toolbar-right">
          <el-checkbox v-model="showDevices" size="small" @change="renderDeviceMarkers">显示设备</el-checkbox>
          <el-radio-group v-model="mapLayerMode" size="small" @change="onLayerChange">
            <el-radio-button value="vec">矢量</el-radio-button>
            <el-radio-button value="img">影像</el-radio-button>
          </el-radio-group>
        </div>
      </div>

      <!-- Geometry Adjustment Toolbar (active for new draft or existing fence) -->
      <div v-if="adjustSession" class="gf-adjust-bar">
        <div class="gf-adjust-info">
          <el-tag type="warning" effect="dark" size="small">
            {{ adjustSession.mode === 'create' ? '正在调整新围栏' : `正在调形：${adjustSession.fence?.name || ''}` }}
          </el-tag>
          <el-tag v-if="adjustMode === 'rotate'" type="primary" effect="plain" size="small">
            旋转角度: {{ rotateAngleDeg }}°
          </el-tag>
          <span class="gf-adjust-hint">
            {{
              adjustMode === 'rotate'
                ? '拖拽任意顶点即可围绕橙色中心轴旋转任意角度'
                : adjustMode === 'drag'
                  ? '按住围栏内部可整体拖拽平移位置'
                  : adjustSession.fenceType === 'circle'
                    ? '拖拽中心点可移动位置，拖拽边缘控制点可调整半径'
                    : '拖拽白色顶点可微调形状，拖拽半透明中点可新增顶点，右键顶点可删除'
            }}
          </span>
        </div>

        <div class="gf-adjust-actions">
          <el-button-group size="small">
            <el-button :type="adjustMode === 'vertex' ? 'primary' : 'default'" @click="applyAdjustMode('vertex')">
              拖拽顶点
            </el-button>
            <el-tooltip
              content="圆形围栏无需旋转"
              placement="top"
              :disabled="adjustSession.fenceType !== 'circle'"
            >
              <span>
                <el-button
                  :type="adjustMode === 'rotate' ? 'primary' : 'default'"
                  :disabled="adjustSession.fenceType === 'circle'"
                  @click="applyAdjustMode('rotate')"
                >
                  旋转围栏
                </el-button>
              </span>
            </el-tooltip>
            <el-button :type="adjustMode === 'drag' ? 'primary' : 'default'" @click="applyAdjustMode('drag')">
              整体平移
            </el-button>
          </el-button-group>

          <el-button
            v-if="adjustSession.mode === 'create'"
            type="success"
            size="small"
            @click="openSaveDraftDialog"
          >
            保存围栏
          </el-button>
          <el-button
            v-else
            type="success"
            size="small"
            :loading="savingGeometry"
            @click="saveEditGeometry"
          >
            保存图形
          </el-button>

          <el-button size="small" @click="cancelAdjustSession">
            {{ adjustSession.mode === 'create' ? '放弃绘制' : '取消调形' }}
          </el-button>
        </div>
      </div>

      <div ref="mapEl" class="gf-map" :class="{ 'is-interacting': isDrawing || adjustSession !== null }"></div>
    </div>
  </div>

  <!-- Create/Edit Geofence Metadata Dialog -->
  <el-dialog v-model="dialogVisible" :title="editingId ? '编辑电子围栏' : '保存新电子围栏'" width="460px">
    <el-form :model="form" label-width="92px">
      <el-form-item label="围栏名称">
        <el-input v-model="form.name" placeholder="如 北京核心运营区" />
      </el-form-item>
      <el-form-item label="所属组织">
        <el-tree-select
          v-model="form.org_id"
          :data="orgTree"
          :props="{ label: 'name', value: 'id', children: 'children' }"
          check-strictly
          style="width: 100%"
        />
      </el-form-item>
      <el-form-item label="触发规则">
        <el-radio-group v-model="form.rule_type">
          <el-radio value="both">进出均告警</el-radio>
          <el-radio value="enter">仅进入</el-radio>
          <el-radio value="exit">仅离开</el-radio>
        </el-radio-group>
      </el-form-item>
      <el-form-item label="生效范围">
        <el-radio-group v-model="form.bind_scope">
          <el-radio value="org">所属组织全量设备</el-radio>
          <el-radio value="devices">指定设备</el-radio>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="form.bind_scope === 'devices'" label="绑定设备">
        <el-select v-model="form.device_ids" multiple filterable style="width: 100%">
          <el-option
            v-for="d in deviceList"
            :key="d.id"
            :label="`${d.plate_no || d.phone} (${d.phone})`"
            :value="d.id"
          />
        </el-select>
      </el-form-item>
      <el-form-item label="启用状态">
        <el-switch v-model="form.enabled" />
      </el-form-item>
      <el-form-item label="备注">
        <el-input v-model="form.remark" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="cancelDialog">{{ adjustSession?.mode === 'create' ? '返回微调' : '取消' }}</el-button>
      <el-button type="primary" @click="saveFence">保存围栏</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import L from 'leaflet'
import '@geoman-io/leaflet-geoman-free'
import '@geoman-io/leaflet-geoman-free/dist/leaflet-geoman.css'
import { ElMessage } from 'element-plus'
import http from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { createTiandituMap, createVehicleDivIcon, type TiandituMapController } from '@/composables/useTiandituMap'
import { extractFencePayloadFromLayer, geoJsonToPolygonLatLngs } from '@/utils/geofenceGeometry'
import type { DeviceSnapshot, GeofenceItem, OrgNode } from '@/types'

type AdjustMode = 'vertex' | 'rotate' | 'drag'

interface AdjustSessionState {
  mode: 'create' | 'edit'
  fenceType: 'circle' | 'polygon'
  fence?: GeofenceItem
}

const ACTIVE_EDIT_STYLE: L.PathOptions = {
  color: '#f97316',
  weight: 2.5,
  fillColor: '#fb923c',
  fillOpacity: 0.22,
}

const route = useRoute()
const auth = useAuthStore()
const mapEl = ref<HTMLElement | null>(null)
let mapCtrl: TiandituMapController | null = null
let fenceLayerGroup: L.LayerGroup | null = null
let deviceLayerGroup: L.LayerGroup | null = null
let activeLayer: L.Layer | null = null
let pivotMarker: L.Marker | null = null
const layerById = new Map<number, L.Layer>()
const deviceMarkersByPhone = new Map<string, L.Marker>()

const fences = ref<GeofenceItem[]>([])
const orgTree = ref<OrgNode[]>([])
const deviceList = ref<DeviceSnapshot[]>([])
const selectedJumpPhone = ref('')
const showDevices = ref(true)
const mapLayerMode = ref<'vec' | 'img'>('vec')
const isDrawing = ref(false)
const drawShape = ref<string>('')
const dialogVisible = ref(false)
const editingId = ref<number | null>(null)

const adjustSession = ref<AdjustSessionState | null>(null)
const adjustMode = ref<AdjustMode>('vertex')
const rotateAngleDeg = ref(0)
const savingGeometry = ref(false)

const selectedJumpDevice = computed(() =>
  selectedJumpPhone.value ? deviceList.value.find((d) => d.phone === selectedJumpPhone.value) || null : null,
)

const form = reactive({
  org_id: 1,
  name: '',
  fence_type: 'polygon' as 'polygon' | 'circle',
  rule_type: 'both' as 'enter' | 'exit' | 'both',
  bind_scope: 'org' as 'org' | 'devices',
  center_lng: 0,
  center_lat: 0,
  radius_m: 0,
  geojson: null as any,
  enabled: true,
  remark: '',
  device_ids: [] as number[],
})

function hasValidCoords(d: DeviceSnapshot | null | undefined): boolean {
  if (!d || d.last_lng == null || d.last_lat == null) return false
  return !(d.last_lng === 0 && d.last_lat === 0)
}

function onLayerChange(mode: 'vec' | 'img') {
  mapCtrl?.setBaseLayer(mode)
}

function finalizeLayerModes(layer: L.Layer | null) {
  if (!layer) return
  const pm = (layer as any).pm
  if (!pm) return
  if (pm.rotateEnabled?.()) pm.disableRotate()
  if (pm.enabled?.()) pm.disable()
  if (pm.layerDragEnabled?.()) pm.disableLayerDrag()
}

function removePivotMarker() {
  if (pivotMarker && mapCtrl) {
    mapCtrl.map.removeLayer(pivotMarker)
    pivotMarker = null
  }
}

function updatePivotMarker() {
  if (!mapCtrl || !activeLayer || adjustMode.value !== 'rotate') return
  const bounds = (activeLayer as any).getBounds?.()
  if (!bounds || !bounds.isValid?.()) return
  const center = bounds.getCenter()
  if (!pivotMarker) {
    pivotMarker = L.marker(center, {
      icon: L.divIcon({
        className: 'rotate-pivot-icon',
        iconSize: [18, 18],
        iconAnchor: [9, 9],
        html: '<div class="rotate-pivot-dot"></div>',
      }),
      interactive: false,
      pmIgnore: true,
    } as any).addTo(mapCtrl.map)
  } else {
    pivotMarker.setLatLng(center)
  }
}

function clearAdjustSession() {
  removePivotMarker()
  if (activeLayer && mapCtrl) {
    finalizeLayerModes(activeLayer)
    mapCtrl.map.removeLayer(activeLayer)
  }
  activeLayer = null
  adjustSession.value = null
  adjustMode.value = 'vertex'
  rotateAngleDeg.value = 0
}

function applyAdjustMode(mode: AdjustMode) {
  if (!adjustSession.value || !activeLayer || !mapCtrl) return
  if (mode === 'rotate' && adjustSession.value.fenceType === 'circle') return

  removePivotMarker()
  finalizeLayerModes(activeLayer)
  adjustMode.value = mode

  const pm = (activeLayer as any).pm
  if (!pm) return

  if (mode === 'vertex') {
    pm.enable({
      snappable: true,
      snapDistance: 20,
      allowSelfIntersection: false,
      hideMiddleMarkers: false,
    })
  } else if (mode === 'rotate') {
    pm.enableRotate()
    updatePivotMarker()
    const rawAngle = pm.getAngle?.() || 0
    rotateAngleDeg.value = Math.round(((rawAngle % 360) + 360) % 360)
  } else if (mode === 'drag') {
    pm.enableLayerDrag()
  }
}

function startAdjustSession(session: AdjustSessionState, layer: L.Layer) {
  clearAdjustSession()
  activeLayer = layer
  adjustSession.value = session
  applyAdjustMode('vertex')
}

function cancelAdjustSession() {
  clearAdjustSession()
  renderFences()
}

function toggleDraw(shape: 'Circle' | 'Polygon' | 'Rectangle') {
  const pmMap = mapCtrl?.map as any
  if (!pmMap?.pm) return
  if (drawShape.value === shape) {
    pmMap.pm.disableDraw()
    return
  }
  if (adjustSession.value) {
    clearAdjustSession()
    renderFences()
  }
  pmMap.pm.enableDraw(shape, { snappable: true, snapDistance: 20 })
}

function renderDeviceMarkers() {
  if (!mapCtrl) return
  if (deviceLayerGroup) {
    mapCtrl.map.removeLayer(deviceLayerGroup)
    deviceLayerGroup = null
  }
  deviceMarkersByPhone.clear()
  if (!showDevices.value) return

  deviceLayerGroup = L.layerGroup().addTo(mapCtrl.map)
  for (const d of deviceList.value) {
    if (!hasValidCoords(d)) continue
    const label = d.plate_no || d.alias || d.phone
    const marker = L.marker([d.last_lat!, d.last_lng!], {
      icon: createVehicleDivIcon(label, d.online, d.last_alarm_sign > 0, d.last_direction),
      pmIgnore: true,
    } as any)
    marker.bindTooltip(`${label} · ${d.phone} (${d.online ? '在线' : '离线'})`)
    marker.on('click', () => {
      if (isDrawing.value || adjustSession.value) return
      selectedJumpPhone.value = d.phone
      jumpToDevice(d.phone, true)
    })
    marker.addTo(deviceLayerGroup)
    deviceMarkersByPhone.set(d.phone, marker)
  }
}

function jumpToDevice(phone: string, silent = false) {
  if (!mapCtrl || !phone) return
  const dev = deviceList.value.find((d) => d.phone === phone)
  if (!dev) return
  if (!hasValidCoords(dev)) {
    if (!silent) {
      ElMessage.warning('该设备暂无有效定位坐标')
    }
    return
  }
  mapCtrl.map.setView([dev.last_lat!, dev.last_lng!], 15)
  deviceMarkersByPhone.get(phone)?.openTooltip()
}

function onSelectJumpDevice(phone: string) {
  if (!phone) return
  jumpToDevice(phone)
}

async function loadDevices() {
  const rtData = (await http.get('/realtime/devices')) as any
  deviceList.value = rtData?.items || []
  renderDeviceMarkers()
}

async function loadFences() {
  fences.value = (await http.get('/geofences')) as GeofenceItem[]
  renderFences()
}

async function refreshAll() {
  await Promise.all([loadFences(), loadDevices()])
}

function renderFences() {
  if (!mapCtrl) return
  if (fenceLayerGroup) mapCtrl.map.removeLayer(fenceLayerGroup)
  fenceLayerGroup = L.layerGroup().addTo(mapCtrl.map)
  layerById.clear()

  for (const f of fences.value) {
    const color = f.enabled ? '#2563eb' : '#94a3b8'
    let layer: L.Layer | null = null
    if (f.fence_type === 'circle' && f.center_lat != null && f.center_lng != null && f.radius_m) {
      layer = L.circle([f.center_lat, f.center_lng], {
        radius: f.radius_m,
        color,
        fillOpacity: 0.16,
        pmIgnore: true,
      } as any)
    } else if (f.geojson) {
      const rings = geoJsonToPolygonLatLngs(f.geojson)
      if (rings) {
        layer = L.polygon(rings, {
          color,
          weight: 2,
          fillOpacity: 0.16,
          pmIgnore: true,
        } as any)
      } else {
        layer = L.geoJSON(f.geojson, {
          style: { color, weight: 2, fillOpacity: 0.16 },
          pmIgnore: true,
        } as any)
      }
    }
    if (layer) {
      const ruleText = f.rule_type === 'enter' ? '仅进入' : f.rule_type === 'exit' ? '仅离开' : '进出均告警'
      layer.bindTooltip(`${f.name} (${ruleText})`)
      layer.addTo(fenceLayerGroup)
      layerById.set(f.id, layer)
    }
  }
}

function focusFence(row: GeofenceItem) {
  if (!mapCtrl) return
  const layer = layerById.get(row.id) as any
  if (layer?.getBounds) {
    mapCtrl.map.fitBounds(layer.getBounds(), { padding: [40, 40] })
  } else if (row.center_lat != null && row.center_lng != null) {
    mapCtrl.map.setView([row.center_lat, row.center_lng], 14)
  }
}

function startEditGeometry(row: GeofenceItem) {
  if (!mapCtrl) return
  const pmMap = mapCtrl.map as any
  if (pmMap?.pm && isDrawing.value) {
    pmMap.pm.disableDraw()
  }
  clearAdjustSession()
  renderFences()
  focusFence(row)

  const existingStatic = layerById.get(row.id)
  if (existingStatic && fenceLayerGroup) {
    fenceLayerGroup.removeLayer(existingStatic)
  }

  let editLayer: L.Layer | null = null
  if (row.fence_type === 'circle' && row.center_lat != null && row.center_lng != null && row.radius_m) {
    editLayer = L.circle([row.center_lat, row.center_lng], {
      radius: row.radius_m,
      ...ACTIVE_EDIT_STYLE,
    }).addTo(mapCtrl.map)
  } else if (row.geojson) {
    const rings = geoJsonToPolygonLatLngs(row.geojson)
    if (rings) {
      editLayer = L.polygon(rings, ACTIVE_EDIT_STYLE).addTo(mapCtrl.map)
    }
  }

  if (!editLayer) {
    ElMessage.error('该围栏几何数据无效，无法调形')
    renderFences()
    return
  }

  startAdjustSession({ mode: 'edit', fenceType: row.fence_type, fence: row }, editLayer)
}

function openSaveDraftDialog() {
  if (!adjustSession.value || adjustSession.value.mode !== 'create' || !activeLayer) return
  finalizeLayerModes(activeLayer)
  const payload = extractFencePayloadFromLayer(activeLayer, adjustSession.value.fenceType)
  Object.assign(form, {
    fence_type: payload.fence_type,
    center_lng: payload.center_lng,
    center_lat: payload.center_lat,
    radius_m: payload.radius_m,
    geojson: payload.geojson,
  })
  editingId.value = null
  dialogVisible.value = true
}

async function saveEditGeometry() {
  const session = adjustSession.value
  if (!session || session.mode !== 'edit' || !session.fence || !activeLayer) return
  savingGeometry.value = true
  try {
    finalizeLayerModes(activeLayer)
    const f = session.fence
    const payload = extractFencePayloadFromLayer(activeLayer, session.fenceType)
    await http.put(`/geofences/${f.id}`, {
      org_id: f.org_id,
      name: f.name,
      fence_type: payload.fence_type,
      rule_type: f.rule_type,
      bind_scope: f.bind_scope,
      center_lng: payload.center_lng,
      center_lat: payload.center_lat,
      radius_m: payload.radius_m,
      geojson: payload.geojson,
      enabled: f.enabled,
      remark: f.remark || '',
      device_ids: f.device_ids || [],
    })
    ElMessage.success('围栏图形已保存')
    clearAdjustSession()
    await loadFences()
  } catch (err) {
    applyAdjustMode(adjustMode.value)
    throw err
  } finally {
    savingGeometry.value = false
  }
}

function openEdit(row: GeofenceItem) {
  editingId.value = row.id
  Object.assign(form, {
    org_id: row.org_id,
    name: row.name,
    fence_type: row.fence_type,
    rule_type: row.rule_type,
    bind_scope: row.bind_scope,
    center_lng: row.center_lng || 0,
    center_lat: row.center_lat || 0,
    radius_m: row.radius_m || 0,
    geojson: row.geojson,
    enabled: row.enabled,
    remark: row.remark || '',
    device_ids: row.device_ids || [],
  })
  dialogVisible.value = true
}

function cancelDialog() {
  dialogVisible.value = false
  if (adjustSession.value?.mode === 'create' && activeLayer) {
    applyAdjustMode(adjustMode.value)
  }
}

async function saveFence() {
  if (!form.name.trim()) {
    ElMessage.warning('请输入围栏名称')
    return
  }
  if (editingId.value) {
    await http.put(`/geofences/${editingId.value}`, form)
    ElMessage.success('围栏更新成功')
  } else {
    await http.post('/geofences', form)
    ElMessage.success('电子围栏已创建')
  }
  clearAdjustSession()
  dialogVisible.value = false
  await loadFences()
}

async function removeFence(id: number) {
  if (adjustSession.value?.fence?.id === id) {
    clearAdjustSession()
  }
  await http.delete(`/geofences/${id}`)
  ElMessage.success('围栏已删除')
  await loadFences()
}

onMounted(async () => {
  await auth.fetchPublicConfig()
  const [orgsData, rtData] = await Promise.all([
    http.get('/orgs') as Promise<any>,
    http.get('/realtime/devices') as Promise<any>,
  ])
  orgTree.value = orgsData?.tree || []
  deviceList.value = rtData?.items || []

  if (mapEl.value) {
    mapCtrl = createTiandituMap(mapEl.value, auth.mapConfig.tianditu_token)
    const pmMap = mapCtrl.map as any
    if (auth.hasPerm('geofence:write') && pmMap.pm) {
      pmMap.pm.setLang('zh')
      pmMap.pm.addControls({
        position: 'topleft',
        drawMarker: false,
        drawCircleMarker: false,
        drawPolyline: false,
        drawText: false,
        editMode: false,
        dragMode: false,
        cutPolygon: false,
        removalMode: false,
        rotateMode: false,
      })
      mapCtrl.map.on('pm:globaldrawmodetoggled', (e: any) => {
        isDrawing.value = Boolean(e.enabled)
        drawShape.value = e.enabled ? (e.shape || '') : ''
      })
      mapCtrl.map.on('pm:rotate', (e: any) => {
        const layerPm = e?.layer?.pm || (activeLayer as any)?.pm
        const rawAngle = layerPm?.getAngle?.() ?? 0
        rotateAngleDeg.value = Math.round(((rawAngle % 360) + 360) % 360)
      })
      mapCtrl.map.on('pm:rotateend', () => {
        updatePivotMarker()
      })
      mapCtrl.map.on('pm:dragend', () => {
        updatePivotMarker()
      })
      mapCtrl.map.on('pm:create', (e: any) => {
        if (!mapCtrl) return
        let draftLayer: L.Layer = e.layer
        let fenceType: 'circle' | 'polygon' = 'polygon'

        if (e.shape === 'Circle') {
          fenceType = 'circle'
          if ((draftLayer as any).setStyle) {
            ;(draftLayer as L.Path).setStyle(ACTIVE_EDIT_STYLE)
          }
        } else if (e.shape === 'Rectangle') {
          // Convert Rectangle to standard Polygon so free vertex dragging and rotation work without bounds snapping.
          const latlngs = (e.layer as L.Rectangle).getLatLngs()
          mapCtrl.map.removeLayer(e.layer)
          draftLayer = L.polygon(latlngs as any, ACTIVE_EDIT_STYLE).addTo(mapCtrl.map)
        } else if ((draftLayer as any).setStyle) {
          ;(draftLayer as L.Path).setStyle(ACTIVE_EDIT_STYLE)
        }

        editingId.value = null
        form.org_id = auth.user?.org_id || 1
        form.name = ''
        form.rule_type = 'both'
        form.bind_scope = 'org'
        form.enabled = true
        form.remark = ''
        const matchedDev = selectedJumpPhone.value
          ? deviceList.value.find((d) => d.phone === selectedJumpPhone.value)
          : undefined
        form.device_ids = matchedDev ? [matchedDev.id] : []

        // Wait a tick so Geoman completes Draw.disable() before enabling vertex edit mode.
        window.setTimeout(() => {
          if (!mapCtrl) return
          startAdjustSession({ mode: 'create', fenceType }, draftLayer)
        }, 0)
      })
    }
    renderDeviceMarkers()
  }

  await loadFences()

  const queryPhone = typeof route.query.phone === 'string' ? route.query.phone.trim() : ''
  if (queryPhone && deviceList.value.some((d) => d.phone === queryPhone)) {
    selectedJumpPhone.value = queryPhone
    jumpToDevice(queryPhone)
  } else if (fences.value.length === 0) {
    const firstLocated =
      deviceList.value.find((d) => d.online && hasValidCoords(d)) ||
      deviceList.value.find((d) => hasValidCoords(d))
    if (firstLocated) {
      selectedJumpPhone.value = firstLocated.phone
      jumpToDevice(firstLocated.phone, true)
    }
  }
})

onBeforeUnmount(() => {
  clearAdjustSession()
  mapCtrl?.destroy()
})
</script>

<style scoped>
.gf-wrap {
  display: grid;
  grid-template-columns: 480px 1fr;
  gap: 12px;
  height: calc(100vh - 84px);
}
.gf-list {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.gf-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-weight: 600;
  margin-bottom: 10px;
}
.gf-map-box {
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.gf-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.gf-toolbar-left,
.gf-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.gf-adjust-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px 12px;
  border-radius: 6px;
  background: #fff7ed;
  border: 1px solid #fed7aa;
}
.gf-adjust-info {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.gf-adjust-hint {
  font-size: 12px;
  color: #9a3412;
}
.gf-adjust-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.dev-opt {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  width: 100%;
}
.gf-map {
  flex: 1;
  border-radius: 8px;
  overflow: hidden;
}
:deep(.gf-map.is-interacting .vehicle-marker-wrap) {
  pointer-events: none !important;
}
:deep(.rotate-pivot-dot) {
  width: 14px;
  height: 14px;
  border-radius: 50%;
  background: #f97316;
  border: 2px solid #fff;
  box-shadow: 0 0 0 4px rgba(249, 115, 22, 0.28);
}
</style>
