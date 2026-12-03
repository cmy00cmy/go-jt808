<template>
  <div class="gf-wrap">
    <!-- Left List -->
    <div class="gf-list page-card">
      <div class="gf-head">
        <span>电子围栏列表</span>
        <el-button size="small" type="primary" plain @click="loadFences">刷新</el-button>
      </div>
      <el-alert
        v-if="auth.hasPerm('geofence:write')"
        title="在右侧地图使用多边形或圆形工具绘制围栏后自动弹出保存表单"
        type="info"
        :closable="false"
        style="margin-bottom: 10px"
      />
      <el-table :data="fences" size="small" border style="width: 100%" @row-click="focusFence">
        <el-table-column prop="name" label="名称" min-width="110" />
        <el-table-column label="类型" width="72">
          <template #default="{ row }">{{ row.fence_type === 'circle' ? '圆形' : '多边形' }}</template>
        </el-table-column>
        <el-table-column label="规则" width="72">
          <template #default="{ row }">
            {{ row.rule_type === 'enter' ? '进' : row.rule_type === 'exit' ? '出' : '进出' }}
          </template>
        </el-table-column>
        <el-table-column label="启用" width="66">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '开' : '关' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="110">
          <template #default="{ row }">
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
      <div ref="mapEl" class="gf-map"></div>
    </div>
  </div>

  <!-- Create/Edit Geofence Dialog -->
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
      <el-button @click="cancelDialog">取消</el-button>
      <el-button type="primary" @click="saveFence">保存围栏</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import L from 'leaflet'
import '@geoman-io/leaflet-geoman-free'
import '@geoman-io/leaflet-geoman-free/dist/leaflet-geoman.css'
import { ElMessage } from 'element-plus'
import http from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { createTiandituMap, type TiandituMapController } from '@/composables/useTiandituMap'
import type { DeviceSnapshot, GeofenceItem, OrgNode } from '@/types'

const auth = useAuthStore()
const mapEl = ref<HTMLElement | null>(null)
let mapCtrl: TiandituMapController | null = null
let fenceLayerGroup: L.LayerGroup | null = null
let tempLayer: L.Layer | null = null
const layerById = new Map<number, L.Layer>()

const fences = ref<GeofenceItem[]>([])
const orgTree = ref<OrgNode[]>([])
const deviceList = ref<DeviceSnapshot[]>([])
const dialogVisible = ref(false)
const editingId = ref<number | null>(null)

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

async function loadFences() {
  fences.value = (await http.get('/geofences')) as GeofenceItem[]
  renderFences()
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
      })
    } else if (f.geojson) {
      layer = L.geoJSON(f.geojson, {
        style: { color, weight: 2, fillOpacity: 0.16 },
      })
    }
    if (layer) {
      layer.bindTooltip(`${f.name} (${f.rule_type})`)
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
  if (tempLayer && mapCtrl) {
    mapCtrl.map.removeLayer(tempLayer)
    tempLayer = null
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
  if (tempLayer && mapCtrl) {
    mapCtrl.map.removeLayer(tempLayer)
    tempLayer = null
  }
  dialogVisible.value = false
  await loadFences()
}

async function removeFence(id: number) {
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
      mapCtrl.map.on('pm:create', (e: any) => {
        if (tempLayer && mapCtrl) mapCtrl.map.removeLayer(tempLayer)
        tempLayer = e.layer
        editingId.value = null
        form.org_id = auth.user?.org_id || 1
        form.name = ''
        form.rule_type = 'both'
        form.bind_scope = 'org'
        form.enabled = true
        form.remark = ''
        form.device_ids = []

        if (e.shape === 'Circle') {
          const ll = e.layer.getLatLng()
          form.fence_type = 'circle'
          form.center_lng = ll.lng
          form.center_lat = ll.lat
          form.radius_m = Math.round(e.layer.getRadius())
          form.geojson = { type: 'Point', coordinates: [ll.lng, ll.lat] }
        } else {
          form.fence_type = 'polygon'
          form.geojson = e.layer.toGeoJSON()
        }
        dialogVisible.value = true
      })
    }
  }
  await loadFences()
})

onBeforeUnmount(() => {
  mapCtrl?.destroy()
})
</script>

<style scoped>
.gf-wrap {
  display: grid;
  grid-template-columns: 420px 1fr;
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
}
.gf-map {
  flex: 1;
  border-radius: 8px;
  overflow: hidden;
}
</style>
