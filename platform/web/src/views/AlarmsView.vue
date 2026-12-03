<template>
  <div class="alarms-page">
    <div class="stats-row">
      <div class="page-card stat-box">
        <div class="s-label">待处理告警</div>
        <div class="s-val" style="color: #ef4444">{{ stats.unhandled }}</div>
      </div>
      <div class="page-card stat-box">
        <div class="s-label">今日告警总数</div>
        <div class="s-val">{{ stats.today_total }}</div>
      </div>
    </div>

    <div class="page-card">
      <div class="toolbar">
        <div class="left">
          <el-input v-model="filters.phone" placeholder="终端编号" clearable style="width: 160px" />
          <el-select v-model="filters.alarm_source" clearable placeholder="告警来源" style="width: 130px">
            <el-option label="终端上报" value="terminal" />
            <el-option label="电子围栏" value="geofence" />
          </el-select>
          <el-select v-model="filters.status" clearable placeholder="处理状态" style="width: 120px">
            <el-option label="未处理" value="0" />
            <el-option label="已处理" value="1" />
          </el-select>
          <el-button type="primary" @click="loadAlarms">查询</el-button>
        </div>
        <div class="right">
          <el-button
            v-if="auth.hasPerm('alarm:handle')"
            type="warning"
            :disabled="selectedIds.length === 0"
            @click="batchHandle"
          >
            批量消警 ({{ selectedIds.length }})
          </el-button>
        </div>
      </div>

      <el-table
        :data="items"
        v-loading="loading"
        border
        stripe
        style="margin-top: 12px"
        @selection-change="(rows: AlarmItem[]) => (selectedIds = rows.map((r) => r.id))"
      >
        <el-table-column type="selection" width="44" />
        <el-table-column prop="phone" label="终端编号" width="135" />
        <el-table-column prop="plate_no" label="设备名称" width="130" />
        <el-table-column label="来源" width="95">
          <template #default="{ row }">
            <el-tag :type="row.alarm_source === 'geofence' ? 'warning' : 'danger'" size="small">
              {{ row.alarm_source === 'geofence' ? '电子围栏' : '终端告警' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="告警类型" width="160">
          <template #default="{ row }">{{ formatAlarmType(row.alarm_type) }}</template>
        </el-table-column>
        <el-table-column prop="geofence_name" label="关联围栏" width="130" />
        <el-table-column label="坐标 (WGS-84)" width="185">
          <template #default="{ row }">{{ row.lng.toFixed(6) }}, {{ row.lat.toFixed(6) }}</template>
        </el-table-column>
        <el-table-column label="触发时间" width="170">
          <template #default="{ row }">{{ new Date(row.gps_time).toLocaleString() }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.status === 1 ? 'success' : 'danger'" size="small">
              {{ row.status === 1 ? '已处理' : '待处理' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="handle_remark" label="处理备注" min-width="120" />
        <el-table-column label="操作" width="100" fixed="right">
          <template #default="{ row }">
            <el-button v-if="row.status === 0 && auth.hasPerm('alarm:handle')" link type="primary" size="small" @click="openHandle(row)">
              消警
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          layout="total, prev, pager, next"
          @current-change="loadAlarms"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { formatAlarmType } from '@/utils/alarmLabels'
import type { AlarmItem } from '@/types'

const auth = useAuthStore()
const loading = ref(false)
const items = ref<AlarmItem[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const selectedIds = ref<number[]>([])
const stats = reactive({ unhandled: 0, today_total: 0 })
const filters = reactive({ phone: '', alarm_source: '', status: '' })

async function loadStats() {
  const data: any = await http.get('/alarms/stats')
  stats.unhandled = data?.unhandled || 0
  stats.today_total = data?.today_total || 0
}

async function loadAlarms() {
  loading.value = true
  try {
    const params: Record<string, any> = { page: page.value, page_size: pageSize.value }
    if (filters.phone) params.phone = filters.phone
    if (filters.alarm_source) params.alarm_source = filters.alarm_source
    if (filters.status !== '') params.status = filters.status
    const data: any = await http.get('/alarms', { params })
    items.value = data?.items || []
    total.value = data?.total || 0
  } finally {
    loading.value = false
  }
}

async function openHandle(row: AlarmItem) {
  const { value } = await ElMessageBox.prompt('请输入消警备注', '处理告警', {
    confirmButtonText: '确定',
    cancelButtonText: '取消',
    inputPlaceholder: '例如：已核实，正常行驶',
  })
  await http.put(`/alarms/${row.id}/handle`, { remark: value || '已处理' })
  ElMessage.success('已消警')
  await Promise.all([loadStats(), loadAlarms()])
}

async function batchHandle() {
  const { value } = await ElMessageBox.prompt(`批量处理 ${selectedIds.value.length} 条告警`, '批量消警', {
    confirmButtonText: '确定',
    cancelButtonText: '取消',
  })
  await http.post('/alarms/batch-handle', { ids: selectedIds.value, remark: value || '批量已处理' })
  ElMessage.success('批量消警成功')
  await Promise.all([loadStats(), loadAlarms()])
}

onMounted(async () => {
  await Promise.all([loadStats(), loadAlarms()])
})
</script>

<style scoped>
.alarms-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.stats-row {
  display: grid;
  grid-template-columns: repeat(2, 220px);
  gap: 12px;
}
.stat-box .s-label {
  font-size: 12px;
  color: #64748b;
}
.stat-box .s-val {
  margin-top: 4px;
  font-size: 24px;
  font-weight: 700;
}
.toolbar {
  display: flex;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}
.left {
  display: flex;
  gap: 8px;
}
.pager {
  margin-top: 14px;
  display: flex;
  justify-content: flex-end;
}
</style>
