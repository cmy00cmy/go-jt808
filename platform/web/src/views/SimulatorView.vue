<template>
  <div class="sim-page">
    <div class="page-card">
      <div class="card-title">启动模拟 JT808 终端（真实 TCP 注册/鉴权/定位上报）</div>
      <el-form :model="form" inline style="margin-top: 12px">
        <el-form-item label="终端手机号">
          <el-input v-model="form.phone" placeholder="如 13800138001" style="width: 170px" />
        </el-form-item>
        <el-form-item label="车牌号">
          <el-input v-model="form.plate_no" placeholder="如 京A·SIM001" style="width: 140px" />
        </el-form-item>
        <el-form-item label="预设路线">
          <el-select v-model="form.route_preset" style="width: 140px">
            <el-option label="北京二环环线" value="beijing" />
            <el-option label="深圳福田中心" value="shenzhen" />
            <el-option label="上海外滩环线" value="shanghai" />
          </el-select>
        </el-form-item>
        <el-form-item label="上报周期(ms)">
          <el-input-number v-model="form.interval_ms" :min="500" :max="30000" :step="500" style="width: 130px" />
        </el-form-item>
        <el-form-item label="速度(km/h)">
          <el-input-number v-model="form.speed_kmh" :min="10" :max="160" :step="5" style="width: 120px" />
        </el-form-item>
        <el-form-item label="周期超速告警">
          <el-switch v-model="form.trigger_alarm" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="starting" @click="startSim">启动模拟设备</el-button>
        </el-form-item>
      </el-form>
    </div>

    <div class="page-card">
      <div class="list-head">
        <span class="card-title">运行中的模拟终端 ({{ sims.length }})</span>
        <div>
          <el-button size="small" @click="loadSims">刷新</el-button>
          <el-button size="small" type="danger" plain :disabled="sims.length === 0" @click="stopAll">全部停止</el-button>
        </div>
      </div>

      <el-table :data="sims" border stripe style="margin-top: 10px">
        <el-table-column prop="phone" label="终端手机号" width="150" />
        <el-table-column prop="plate_no" label="车牌号" width="130" />
        <el-table-column prop="route_preset" label="路线" width="100" />
        <el-table-column prop="interval_ms" label="间隔(ms)" width="95" />
        <el-table-column prop="sent_packets" label="已发位置包" width="110" />
        <el-table-column label="当前 WGS-84 坐标" width="200">
          <template #default="{ row }">{{ row.last_lng.toFixed(6) }}, {{ row.last_lat.toFixed(6) }}</template>
        </el-table-column>
        <el-table-column prop="last_text_msg" label="最近收到平台文本(0x8300)" min-width="160" />
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button link type="danger" size="small" @click="stopOne(row.phone)">停止</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import http from '@/api/http'

const sims = ref<any[]>([])
const starting = ref(false)
const form = reactive({
  phone: '13800138001',
  plate_no: '京A·SIM001',
  route_preset: 'beijing',
  interval_ms: 2000,
  speed_kmh: 52,
  trigger_alarm: false,
})

let pollTimer: number | null = null

async function loadSims() {
  sims.value = (await http.get('/simulator')) as any[]
}

async function startSim() {
  starting.value = true
  try {
    await http.post('/simulator/start', form)
    ElMessage.success(`模拟终端 ${form.phone} 已上线`)
    await loadSims()
  } finally {
    starting.value = false
  }
}

async function stopOne(phone: string) {
  await http.post('/simulator/stop', { phone })
  ElMessage.success(`已停止 ${phone}`)
  await loadSims()
}

async function stopAll() {
  await http.post('/simulator/stop', { all: true })
  ElMessage.success('已停止全部模拟终端')
  await loadSims()
}

onMounted(() => {
  loadSims()
  pollTimer = window.setInterval(loadSims, 3000)
})

onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<style scoped>
.sim-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.card-title {
  font-weight: 600;
  font-size: 15px;
}
.list-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
