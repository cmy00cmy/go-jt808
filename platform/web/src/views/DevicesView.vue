<template>
  <div class="page-card">
    <div class="toolbar">
      <div class="left">
        <el-tree-select
          v-model="filterOrgId"
          :data="orgTree"
          :props="{ label: 'name', value: 'id', children: 'children' }"
          check-strictly
          clearable
          placeholder="按组织筛选"
          style="width: 200px"
          @change="loadDevices"
        />
        <el-input v-model="keyword" placeholder="手机号 / 车牌 / 终端ID" clearable style="width: 220px" @keyup.enter="loadDevices" />
        <el-select v-model="onlineFilter" clearable placeholder="在线状态" style="width: 120px" @change="loadDevices">
          <el-option label="在线" value="true" />
          <el-option label="离线" value="false" />
        </el-select>
        <el-button type="primary" @click="loadDevices">查询</el-button>
      </div>
      <div class="right">
        <el-button v-if="auth.hasPerm('device:write')" type="success" @click="openCreate">新增设备</el-button>
      </div>
    </div>

    <el-table :data="items" v-loading="loading" stripe border style="width: 100%; margin-top: 12px">
      <el-table-column prop="phone" label="终端手机号" width="140" />
      <el-table-column prop="plate_no" label="车牌号" width="120" />
      <el-table-column prop="org_name" label="所属组织" width="140" />
      <el-table-column prop="terminal_id" label="终端 ID" width="120" />
      <el-table-column label="状态" width="88">
        <template #default="{ row }">
          <el-tag :type="row.online ? 'success' : 'info'" size="small">{{ row.online ? '在线' : '离线' }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="速度 / ACC" width="130">
        <template #default="{ row }">
          {{ row.last_speed?.toFixed?.(1) ?? 0 }} km/h · {{ row.last_acc ? 'ON' : 'OFF' }}
        </template>
      </el-table-column>
      <el-table-column label="最后定位时间" width="175">
        <template #default="{ row }">{{ row.last_gps_time ? new Date(row.last_gps_time).toLocaleString() : '-' }}</template>
      </el-table-column>
      <el-table-column label="操作" min-width="260" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" size="small" @click="$router.push({ path: '/trajectory', query: { phone: row.phone } })">轨迹</el-button>
          <el-button v-if="auth.hasPerm('device:command')" link type="warning" size="small" @click="openCmdDrawer(row)">下发指令</el-button>
          <el-button v-if="auth.hasPerm('device:write')" link type="primary" size="small" @click="openAssign(row)">划拨组织</el-button>
          <el-button v-if="auth.hasPerm('device:write')" link type="primary" size="small" @click="openEdit(row)">编辑</el-button>
          <el-popconfirm v-if="auth.hasPerm('device:write')" title="确定删除该设备？" @confirm="removeDevice(row.id)">
            <template #reference>
              <el-button link type="danger" size="small">删除</el-button>
            </template>
          </el-popconfirm>
        </template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="page"
        v-model:page-size="pageSize"
        :total="total"
        layout="total, prev, pager, next"
        @current-change="loadDevices"
      />
    </div>
  </div>

  <!-- Create/Edit Device -->
  <el-dialog v-model="editVisible" :title="editingId ? '编辑设备' : '新增设备'" width="480px">
    <el-form :model="form" label-width="92px">
      <el-form-item label="终端手机号">
        <el-input v-model="form.phone" :disabled="Boolean(editingId)" placeholder="如 013800138000" />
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
      <el-form-item label="车牌号"><el-input v-model="form.plate_no" /></el-form-item>
      <el-form-item label="设备别名"><el-input v-model="form.alias" /></el-form-item>
      <el-form-item label="终端 ID"><el-input v-model="form.terminal_id" /></el-form-item>
      <el-form-item label="鉴权码"><el-input v-model="form.auth_code" placeholder="留空默认手机号" /></el-form-item>
      <el-form-item label="备注"><el-input v-model="form.remark" type="textarea" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="editVisible = false">取消</el-button>
      <el-button type="primary" @click="saveDevice">保存</el-button>
    </template>
  </el-dialog>

  <!-- Assign Org -->
  <el-dialog v-model="assignVisible" title="划拨设备至组织" width="400px">
    <el-form label-width="88px">
      <el-form-item label="目标组织">
        <el-tree-select
          v-model="assignOrgId"
          :data="orgTree"
          :props="{ label: 'name', value: 'id', children: 'children' }"
          check-strictly
          style="width: 100%"
        />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="assignVisible = false">取消</el-button>
      <el-button type="primary" @click="confirmAssign">确定划拨</el-button>
    </template>
  </el-dialog>

  <!-- Command Drawer -->
  <el-drawer v-model="cmdVisible" :title="`指令下发 - ${cmdDevice?.plate_no || cmdDevice?.phone || ''}`" size="420px">
    <template v-if="cmdDevice">
      <el-space direction="vertical" fill style="width: 100%">
        <el-card shadow="never">
          <template #header><span>点名位置与参数查询</span></template>
          <el-space>
            <el-button type="primary" @click="runCmd('query-location')">点名定位 (0x8201)</el-button>
            <el-button @click="runCmd('query-params')">查询参数 (0x8104)</el-button>
          </el-space>
        </el-card>

        <el-card shadow="never">
          <template #header><span>下发文本信息 (0x8300)</span></template>
          <el-input v-model="cmdText.text" type="textarea" :rows="2" placeholder="输入调度文本..." />
          <div style="margin: 8px 0; display: flex; gap: 12px">
            <el-checkbox v-model="cmdText.display">终端显示</el-checkbox>
            <el-checkbox v-model="cmdText.tts">TTS播报</el-checkbox>
            <el-checkbox v-model="cmdText.urgent">紧急</el-checkbox>
          </div>
          <el-button type="warning" @click="runCmd('text')">发送文本</el-button>
        </el-card>

        <el-card shadow="never">
          <template #header><span>设置常用参数 (0x8103)</span></template>
          <el-form label-width="110px" size="small">
            <el-form-item label="心跳间隔 (秒)">
              <el-input-number v-model="cmdParams.heartbeat_interval_sec" :min="5" :max="600" />
            </el-form-item>
            <el-form-item label="缺省汇报间隔(秒)">
              <el-input-number v-model="cmdParams.report_interval_sec" :min="1" :max="600" />
            </el-form-item>
            <el-form-item label="最高限速(km/h)">
              <el-input-number v-model="cmdParams.max_speed_kmh" :min="10" :max="240" />
            </el-form-item>
          </el-form>
          <el-button type="primary" plain @click="runCmd('set-params')">下发参数</el-button>
        </el-card>

        <el-card v-if="cmdResult" shadow="never">
          <template #header><span>终端应答结果</span></template>
          <pre class="cmd-pre">{{ JSON.stringify(cmdResult, null, 2) }}</pre>
        </el-card>
      </el-space>
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import http from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import type { OrgNode } from '@/types'

const auth = useAuthStore()
const loading = ref(false)
const items = ref<any[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const keyword = ref('')
const onlineFilter = ref('')
const filterOrgId = ref<number | undefined>()
const orgTree = ref<OrgNode[]>([])

const editVisible = ref(false)
const editingId = ref<number | null>(null)
const form = reactive({
  org_id: 1,
  phone: '',
  terminal_id: '',
  plate_no: '',
  alias: '',
  auth_code: '',
  remark: '',
})

const assignVisible = ref(false)
const assignDeviceId = ref<number>(0)
const assignOrgId = ref<number>(1)

const cmdVisible = ref(false)
const cmdDevice = ref<any>(null)
const cmdResult = ref<any>(null)
const cmdText = reactive({ text: '', display: true, tts: true, urgent: false })
const cmdParams = reactive({ heartbeat_interval_sec: 30, report_interval_sec: 10, max_speed_kmh: 100 })

async function loadOrgs() {
  const data: any = await http.get('/orgs')
  orgTree.value = data?.tree || []
}

async function loadDevices() {
  loading.value = true
  try {
    const params: Record<string, any> = { page: page.value, page_size: pageSize.value }
    if (filterOrgId.value) params.org_id = filterOrgId.value
    if (keyword.value.trim()) params.keyword = keyword.value.trim()
    if (onlineFilter.value) params.online = onlineFilter.value
    const data: any = await http.get('/devices', { params })
    items.value = data?.items || []
    total.value = data?.total || 0
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editingId.value = null
  Object.assign(form, {
    org_id: auth.user?.org_id || 1,
    phone: '',
    terminal_id: '',
    plate_no: '',
    alias: '',
    auth_code: '',
    remark: '',
  })
  editVisible.value = true
}

function openEdit(row: any) {
  editingId.value = row.id
  Object.assign(form, {
    org_id: row.org_id,
    phone: row.phone,
    terminal_id: row.terminal_id,
    plate_no: row.plate_no,
    alias: row.alias,
    auth_code: row.auth_code,
    remark: row.remark,
  })
  editVisible.value = true
}

async function saveDevice() {
  if (editingId.value) {
    await http.put(`/devices/${editingId.value}`, form)
    ElMessage.success('设备更新成功')
  } else {
    await http.post('/devices', form)
    ElMessage.success('设备创建成功')
  }
  editVisible.value = false
  await loadDevices()
}

function openAssign(row: any) {
  assignDeviceId.value = row.id
  assignOrgId.value = row.org_id
  assignVisible.value = true
}

async function confirmAssign() {
  await http.put(`/devices/${assignDeviceId.value}/assign-org`, { org_id: assignOrgId.value })
  ElMessage.success('组织划拨成功')
  assignVisible.value = false
  await loadDevices()
}

async function removeDevice(id: number) {
  await http.delete(`/devices/${id}`)
  ElMessage.success('已删除')
  await loadDevices()
}

function openCmdDrawer(row: any) {
  cmdDevice.value = row
  cmdResult.value = null
  cmdVisible.value = true
}

async function runCmd(kind: string) {
  if (!cmdDevice.value) return
  const phone = cmdDevice.value.phone
  if (kind === 'query-location') {
    cmdResult.value = await http.post(`/devices/${phone}/commands/query-location`)
  } else if (kind === 'query-params') {
    cmdResult.value = await http.post(`/devices/${phone}/commands/query-params`)
  } else if (kind === 'text') {
    if (!cmdText.text.trim()) {
      ElMessage.warning('请输入文本内容')
      return
    }
    cmdResult.value = await http.post(`/devices/${phone}/commands/text`, cmdText)
  } else if (kind === 'set-params') {
    cmdResult.value = await http.post(`/devices/${phone}/commands/set-params`, cmdParams)
  }
  ElMessage.success('指令执行完成')
}

onMounted(async () => {
  await Promise.all([loadOrgs(), loadDevices()])
})
</script>

<style scoped>
.toolbar {
  display: flex;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}
.left {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.pager {
  margin-top: 14px;
  display: flex;
  justify-content: flex-end;
}
.cmd-pre {
  margin: 0;
  font-size: 12px;
  max-height: 220px;
  overflow: auto;
  background: #f8fafc;
  padding: 8px;
  border-radius: 6px;
}
</style>
