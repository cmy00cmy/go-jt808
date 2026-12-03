<template>
  <div class="page-card">
    <div class="toolbar">
      <el-input v-model="filters.phone" placeholder="终端编号" clearable style="width: 170px" />
      <el-select v-model="filters.command_code" clearable placeholder="指令码" style="width: 140px">
        <el-option label="0x8201 点名定位" value="0x8201" />
        <el-option label="0x8300 文本信息" value="0x8300" />
        <el-option label="0x8104 查询参数" value="0x8104" />
        <el-option label="0x8103 设置参数" value="0x8103" />
      </el-select>
      <el-select v-model="filters.status" clearable placeholder="执行状态" style="width: 120px">
        <el-option label="成功" value="success" />
        <el-option label="超时" value="timeout" />
        <el-option label="离线" value="offline" />
        <el-option label="错误" value="error" />
      </el-select>
      <el-button type="primary" @click="loadCommands">查询</el-button>
    </div>

    <el-table :data="items" v-loading="loading" border stripe style="margin-top: 12px">
      <el-table-column prop="id" label="ID" width="75" />
      <el-table-column prop="phone" label="终端编号" width="140" />
      <el-table-column prop="org_name" label="组织" width="130" />
      <el-table-column label="指令" width="160">
        <template #default="{ row }">
          <el-tag size="small" effect="plain">{{ row.command_code }}</el-tag>
          <span style="margin-left: 6px">{{ row.command_name }}</span>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="90">
        <template #default="{ row }">
          <el-tag :type="row.status === 'success' ? 'success' : 'danger'" size="small">{{ row.status }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="operator_name" label="操作人" width="110" />
      <el-table-column prop="error_msg" label="错误信息" min-width="140" />
      <el-table-column label="下发时间" width="175">
        <template #default="{ row }">{{ new Date(row.created_at).toLocaleString() }}</template>
      </el-table-column>
      <el-table-column label="详情" width="80" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" size="small" @click="detailRow = row; detailVisible = true">报文</el-button>
        </template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="page"
        v-model:page-size="pageSize"
        :total="total"
        layout="total, prev, pager, next"
        @current-change="loadCommands"
      />
    </div>
  </div>

  <el-dialog v-model="detailVisible" title="指令请求与应答报文" width="560px">
    <template v-if="detailRow">
      <div class="json-label">请求参数 (Request Payload)</div>
      <pre class="json-pre">{{ JSON.stringify(detailRow.request_payload, null, 2) }}</pre>
      <div class="json-label" style="margin-top: 12px">终端应答 (Response Payload)</div>
      <pre class="json-pre">{{ JSON.stringify(detailRow.response_payload, null, 2) }}</pre>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import http from '@/api/http'

const loading = ref(false)
const items = ref<any[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const filters = reactive({ phone: '', command_code: '', status: '' })
const detailVisible = ref(false)
const detailRow = ref<any>(null)

async function loadCommands() {
  loading.value = true
  try {
    const params: Record<string, any> = { page: page.value, page_size: pageSize.value }
    if (filters.phone) params.phone = filters.phone
    if (filters.command_code) params.command_code = filters.command_code
    if (filters.status) params.status = filters.status
    const data: any = await http.get('/commands', { params })
    items.value = data?.items || []
    total.value = data?.total || 0
  } finally {
    loading.value = false
  }
}

onMounted(loadCommands)
</script>

<style scoped>
.toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.pager {
  margin-top: 14px;
  display: flex;
  justify-content: flex-end;
}
.json-label {
  font-weight: 600;
  font-size: 13px;
  margin-bottom: 6px;
}
.json-pre {
  margin: 0;
  padding: 10px;
  border-radius: 6px;
  background: #f8fafc;
  font-size: 12px;
  max-height: 220px;
  overflow: auto;
}
</style>
