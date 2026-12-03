<template>
  <div class="page-card">
    <el-tabs v-model="activeTab">
      <!-- 1. Organizations -->
      <el-tab-pane v-if="auth.hasPerm('org:read')" label="树形组织架构" name="orgs">
        <div class="tab-bar">
          <el-button v-if="auth.hasPerm('org:write')" type="primary" size="small" @click="openCreateOrg()">新增子组织</el-button>
        </div>
        <el-table :data="orgTree" row-key="id" default-expand-all border style="margin-top: 10px">
          <el-table-column prop="name" label="组织名称" min-width="200" />
          <el-table-column prop="code" label="编码" width="150" />
          <el-table-column prop="path" label="层级路径" width="150" />
          <el-table-column label="标识" width="130">
            <template #default="{ row }">
              <el-tag v-if="row.is_default_unassigned" type="warning" size="small">默认待分配池</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="180">
            <template #default="{ row }">
              <el-button v-if="auth.hasPerm('org:write')" link type="primary" size="small" @click="openCreateOrg(row.id)">加子级</el-button>
              <el-button v-if="auth.hasPerm('org:write')" link type="primary" size="small" @click="renameOrg(row)">重命名</el-button>
              <el-popconfirm v-if="auth.hasPerm('org:write') && row.code !== 'root' && !row.is_default_unassigned" title="确定删除？" @confirm="deleteOrg(row.id)">
                <template #reference>
                  <el-button link type="danger" size="small">删除</el-button>
                </template>
              </el-popconfirm>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <!-- 2. Users -->
      <el-tab-pane v-if="auth.hasPerm('user:read')" label="用户管理" name="users">
        <div class="tab-bar">
          <el-button v-if="auth.hasPerm('user:write')" type="primary" size="small" @click="openUserModal()">新增用户</el-button>
        </div>
        <el-table :data="users" border stripe style="margin-top: 10px">
          <el-table-column prop="username" label="用户名" width="140" />
          <el-table-column prop="display_name" label="姓名" width="130" />
          <el-table-column prop="org_name" label="所属组织" width="150" />
          <el-table-column label="角色">
            <template #default="{ row }">
              <el-tag v-for="r in row.role_names" :key="r" size="small" style="margin-right: 4px">{{ r }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="90">
            <template #default="{ row }">
              <el-tag :type="row.status === 1 ? 'success' : 'danger'" size="small">{{ row.status === 1 ? '启用' : '禁用' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="130">
            <template #default="{ row }">
              <el-button v-if="auth.hasPerm('user:write')" link type="primary" size="small" @click="openUserModal(row)">编辑</el-button>
              <el-popconfirm v-if="auth.hasPerm('user:write')" title="删除该用户？" @confirm="deleteUser(row.id)">
                <template #reference>
                  <el-button link type="danger" size="small">删除</el-button>
                </template>
              </el-popconfirm>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <!-- 3. Roles & Permissions -->
      <el-tab-pane v-if="auth.hasPerm('role:read')" label="RBAC 角色权限" name="roles">
        <div class="tab-bar">
          <el-button v-if="auth.hasPerm('role:write')" type="primary" size="small" @click="openRoleModal()">新增角色</el-button>
        </div>
        <el-table :data="roles" border stripe style="margin-top: 10px">
          <el-table-column prop="name" label="角色名称" width="150" />
          <el-table-column prop="code" label="编码" width="150" />
          <el-table-column prop="description" label="说明" min-width="180" />
          <el-table-column label="权限点数量" width="110">
            <template #default="{ row }">{{ row.permissions?.length || 0 }}</template>
          </el-table-column>
          <el-table-column label="操作" width="130">
            <template #default="{ row }">
              <el-button v-if="auth.hasPerm('role:write')" link type="primary" size="small" @click="openRoleModal(row)">配置权限</el-button>
              <el-popconfirm v-if="auth.hasPerm('role:write') && !row.is_system" title="删除该角色？" @confirm="deleteRole(row.id)">
                <template #reference>
                  <el-button link type="danger" size="small">删除</el-button>
                </template>
              </el-popconfirm>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <!-- 4. API Keys -->
      <el-tab-pane v-if="auth.hasPerm('apikey:manage')" label="组织 API Key" name="apikeys">
        <div class="tab-bar">
          <el-button type="primary" size="small" @click="openCreateAPIKey()">生成 API Key</el-button>
          <a href="/docs" target="_blank" style="margin-left: 12px; font-size: 13px; color: #2563eb">查看 OpenAPI 3.0 文档</a>
        </div>
        <el-table :data="apiKeys" border stripe style="margin-top: 10px">
          <el-table-column prop="name" label="名称" width="150" />
          <el-table-column prop="org_name" label="所属组织" width="140" />
          <el-table-column prop="key_prefix" label="密钥前缀" width="130" />
          <el-table-column label="授权范围">
            <template #default="{ row }">
              <el-tag v-for="s in row.scopes" :key="s" size="small" style="margin-right: 4px">{{ s }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="最近调用" width="170">
            <template #default="{ row }">{{ row.last_used_at ? new Date(row.last_used_at).toLocaleString() : '未使用' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="90">
            <template #default="{ row }">
              <el-button link type="danger" size="small" @click="confirmDeleteAPIKey(row)">吊销</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <!-- 5. Runtime Settings & MQTT -->
      <el-tab-pane v-if="auth.user?.is_super_admin" label="系统运行与 MQTT" name="settings">
        <el-form :model="settingsForm" label-width="150px" style="max-width: 620px; margin-top: 10px">
          <el-form-item label="未知终端自动建档">
            <el-switch v-model="settingsForm.auto_onboard" />
            <span style="margin-left: 10px; font-size: 12px; color: #64748b">
              关闭后进入严格白名单模式，仅允许后台预录入设备接入
            </span>
          </el-form-item>
          <el-form-item label="天地图 Token (tk)">
            <el-input v-model="settingsForm.tianditu_token" placeholder="填入天地图官网申请的浏览器端 Key" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" @click="saveSettings">保存运行配置</el-button>
          </el-form-item>
        </el-form>

        <el-divider />
        <el-descriptions title="MQTT 实时分发状态（小程序 / 外部订阅）" :column="2" border size="small">
          <el-descriptions-item label="启用状态">{{ mqttStatus.enabled ? '已启用' : '未启用 (config.yaml mqtt.enable)' }}</el-descriptions-item>
          <el-descriptions-item label="运行模式 / 连接">{{ mqttStatus.mode || '-' }} · {{ mqttStatus.connected ? '运行中/已连接' : '未连接' }}</el-descriptions-item>
          <el-descriptions-item label="Broker / 监听">{{ mqttStatus.broker || '-' }}</el-descriptions-item>
          <el-descriptions-item label="小程序 WS 端口">{{ mqttStatus.embedded_ws_addr || '-' }}</el-descriptions-item>
          <el-descriptions-item label="已发布 / 丢弃 / 错误" :span="2">{{ mqttStatus.published || 0 }} / {{ mqttStatus.dropped || 0 }} / {{ mqttStatus.errors || 0 }}</el-descriptions-item>
          <el-descriptions-item label="定位 Topic" :span="2">{{ mqttStatus.location_topic_pattern }}</el-descriptions-item>
          <el-descriptions-item label="上下线 Topic" :span="2">{{ mqttStatus.status_topic_pattern }}</el-descriptions-item>
          <el-descriptions-item label="告警 Topic" :span="2">{{ mqttStatus.alarm_topic_pattern }}</el-descriptions-item>
        </el-descriptions>
      </el-tab-pane>
    </el-tabs>
  </div>

  <!-- Create Org Dialog -->
  <el-dialog v-model="orgDialog" title="新增组织" width="420px">
    <el-form :model="orgForm" label-width="88px">
      <el-form-item label="上级组织">
        <el-tree-select v-model="orgForm.parent_id" :data="orgTree" :props="{ label: 'name', value: 'id', children: 'children' }" check-strictly style="width: 100%" />
      </el-form-item>
      <el-form-item label="组织名称"><el-input v-model="orgForm.name" /></el-form-item>
      <el-form-item label="组织编码"><el-input v-model="orgForm.code" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="orgDialog = false">取消</el-button>
      <el-button type="primary" @click="saveOrg">创建</el-button>
    </template>
  </el-dialog>

  <!-- User Dialog -->
  <el-dialog v-model="userDialog" :title="userForm.id ? '编辑用户' : '新增用户'" width="440px">
    <el-form :model="userForm" label-width="88px">
      <el-form-item label="用户名"><el-input v-model="userForm.username" :disabled="Boolean(userForm.id)" /></el-form-item>
      <el-form-item label="显示名称"><el-input v-model="userForm.display_name" /></el-form-item>
      <el-form-item label="密码"><el-input v-model="userForm.password" type="password" :placeholder="userForm.id ? '留空不修改' : '至少6位'" /></el-form-item>
      <el-form-item label="所属组织">
        <el-tree-select v-model="userForm.org_id" :data="orgTree" :props="{ label: 'name', value: 'id', children: 'children' }" check-strictly style="width: 100%" />
      </el-form-item>
      <el-form-item label="分配角色">
        <el-select v-model="userForm.role_ids" multiple style="width: 100%">
          <el-option v-for="r in roles" :key="r.id" :label="r.name" :value="r.id" />
        </el-select>
      </el-form-item>
      <el-form-item label="状态">
        <el-switch v-model="userForm.status" :active-value="1" :inactive-value="0" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="userDialog = false">取消</el-button>
      <el-button type="primary" @click="saveUser">保存</el-button>
    </template>
  </el-dialog>

  <!-- Role Dialog -->
  <el-dialog v-model="roleDialog" :title="roleForm.id ? '配置角色权限' : '新增角色'" width="540px">
    <el-form :model="roleForm" label-width="88px">
      <el-form-item label="角色编码"><el-input v-model="roleForm.code" :disabled="Boolean(roleForm.id)" /></el-form-item>
      <el-form-item label="角色名称"><el-input v-model="roleForm.name" /></el-form-item>
      <el-form-item label="说明"><el-input v-model="roleForm.description" /></el-form-item>
      <el-form-item label="权限点">
        <el-checkbox-group v-model="roleForm.permissions">
          <el-checkbox v-for="p in permissions" :key="p.code" :value="p.code">{{ p.name }} ({{ p.code }})</el-checkbox>
        </el-checkbox-group>
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="roleDialog = false">取消</el-button>
      <el-button type="primary" @click="saveRole">保存</el-button>
    </template>
  </el-dialog>

  <!-- API Key Dialog -->
  <el-dialog v-model="apiKeyDialog" title="生成组织 API Key" width="520px" :close-on-click-modal="false" @closed="resetAPIKeyDialog">
    <el-form :model="apiKeyForm" label-width="88px" :disabled="creatingAPIKey || Boolean(createdRawKey)">
      <el-form-item label="名称"><el-input v-model="apiKeyForm.name" placeholder="如 小程序服务端" /></el-form-item>
      <el-form-item label="所属组织">
        <el-tree-select v-model="apiKeyForm.org_id" :data="orgTree" :props="{ label: 'name', value: 'id', children: 'children' }" check-strictly style="width: 100%" />
      </el-form-item>
      <el-form-item label="授权权限">
        <el-select v-model="apiKeyForm.scopes" multiple style="width: 100%">
          <el-option v-for="p in permissions" :key="p.code" :label="`${p.name} (${p.code})`" :value="p.code" />
        </el-select>
      </el-form-item>
    </el-form>
    <el-alert v-if="createdRawKey" type="success" :closable="false" style="margin-top: 8px">
      <template #title>请立即妥善保存您的 API Key（仅展示一次）：</template>
      <div class="api-key-result">
        <code class="api-key-value">{{ createdRawKey }}</code>
        <el-button type="primary" size="small" @click="copyAPIKey">{{ copiedAPIKey ? '已复制' : '一键复制' }}</el-button>
      </div>
    </el-alert>
    <template #footer>
      <el-button @click="apiKeyDialog = false">关闭</el-button>
      <el-button type="primary" :loading="creatingAPIKey" :disabled="creatingAPIKey || Boolean(createdRawKey)" @click="saveAPIKey">
        {{ createdRawKey ? '已生成' : '生成' }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import type { OrgNode } from '@/types'

const auth = useAuthStore()
const activeTab = ref('orgs')

const orgTree = ref<OrgNode[]>([])
const users = ref<any[]>([])
const roles = ref<any[]>([])
const permissions = ref<any[]>([])
const apiKeys = ref<any[]>([])
const mqttStatus = ref<any>({})
const settingsForm = reactive({ auto_onboard: true, tianditu_token: '' })

const orgDialog = ref(false)
const orgForm = reactive({ parent_id: 1, name: '', code: '' })

const userDialog = ref(false)
const userForm = reactive<any>({ id: 0, org_id: 1, username: '', display_name: '', password: '', role_ids: [], status: 1 })

const roleDialog = ref(false)
const roleForm = reactive<any>({ id: 0, code: '', name: '', description: '', permissions: [] })

const apiKeyDialog = ref(false)
const apiKeyForm = reactive({ org_id: 1, name: '', scopes: ['device:read', 'location:read', 'trajectory:read'] })
const createdRawKey = ref('')
const creatingAPIKey = ref(false)
const copiedAPIKey = ref(false)

async function loadAll() {
  const tasks: Promise<any>[] = []
  if (auth.hasPerm('org:read')) tasks.push(http.get('/orgs').then((d: any) => (orgTree.value = d?.tree || [])))
  if (auth.hasPerm('user:read')) tasks.push(http.get('/users').then((d: any) => (users.value = d || [])))
  if (auth.hasPerm('role:read')) {
    tasks.push(http.get('/roles').then((d: any) => (roles.value = d || [])))
    tasks.push(http.get('/permissions').then((d: any) => (permissions.value = d || [])))
  }
  if (auth.hasPerm('apikey:manage')) tasks.push(http.get('/api-keys').then((d: any) => (apiKeys.value = d || [])))
  if (auth.user?.is_super_admin) {
    tasks.push(
      http.get('/settings').then((d: any) => {
        settingsForm.auto_onboard = Boolean(d?.auto_onboard)
        settingsForm.tianditu_token = d?.map?.tianditu_token || ''
        mqttStatus.value = d?.mqtt || {}
      }),
    )
  }
  await Promise.all(tasks)
}

function openCreateOrg(parentId?: number) {
  orgForm.parent_id = parentId || auth.user?.org_id || 1
  orgForm.name = ''
  orgForm.code = ''
  orgDialog.value = true
}

async function saveOrg() {
  await http.post('/orgs', orgForm)
  ElMessage.success('组织已创建')
  orgDialog.value = false
  await loadAll()
}

async function renameOrg(row: OrgNode) {
  const { value } = await ElMessageBox.prompt('输入新组织名称', '重命名', { inputValue: row.name })
  if (value) {
    await http.put(`/orgs/${row.id}`, { name: value })
    ElMessage.success('已更新')
    await loadAll()
  }
}

async function deleteOrg(id: number) {
  await http.delete(`/orgs/${id}`)
  ElMessage.success('已删除')
  await loadAll()
}

function openUserModal(row?: any) {
  if (row) {
    Object.assign(userForm, {
      id: row.id, org_id: row.org_id, username: row.username,
      display_name: row.display_name, password: '', role_ids: row.role_ids || [], status: row.status,
    })
  } else {
    Object.assign(userForm, { id: 0, org_id: auth.user?.org_id || 1, username: '', display_name: '', password: '', role_ids: [], status: 1 })
  }
  userDialog.value = true
}

async function saveUser() {
  if (userForm.id) {
    await http.put(`/users/${userForm.id}`, userForm)
  } else {
    await http.post('/users', userForm)
  }
  ElMessage.success('保存成功')
  userDialog.value = false
  await loadAll()
}

async function deleteUser(id: number) {
  await http.delete(`/users/${id}`)
  ElMessage.success('已删除')
  await loadAll()
}

function openRoleModal(row?: any) {
  if (row) {
    Object.assign(roleForm, { id: row.id, code: row.code, name: row.name, description: row.description, permissions: [...(row.permissions || [])] })
  } else {
    Object.assign(roleForm, { id: 0, code: '', name: '', description: '', permissions: [] })
  }
  roleDialog.value = true
}

async function saveRole() {
  if (roleForm.id) {
    await http.put(`/roles/${roleForm.id}`, roleForm)
  } else {
    await http.post('/roles', roleForm)
  }
  ElMessage.success('角色已保存')
  roleDialog.value = false
  await loadAll()
}

async function deleteRole(id: number) {
  await http.delete(`/roles/${id}`)
  ElMessage.success('已删除')
  await loadAll()
}

function openCreateAPIKey() {
  apiKeyForm.org_id = auth.user?.org_id || 1
  apiKeyForm.name = ''
  apiKeyForm.scopes = ['device:read', 'location:read', 'trajectory:read']
  resetAPIKeyDialog()
  apiKeyDialog.value = true
}

function resetAPIKeyDialog() {
  createdRawKey.value = ''
  copiedAPIKey.value = false
  creatingAPIKey.value = false
}

async function saveAPIKey() {
  if (creatingAPIKey.value || createdRawKey.value) return
  const trimmedName = apiKeyForm.name.trim()
  if (!trimmedName) {
    ElMessage.warning('请输入 API Key 名称')
    return
  }
  creatingAPIKey.value = true
  try {
    const res: any = await http.post('/api-keys', {
      ...apiKeyForm,
      name: trimmedName,
    })
    createdRawKey.value = res?.api_key || ''
    copiedAPIKey.value = false
    ElMessage.success('API Key 生成成功，请立即复制保存')
    await loadAll()
  } finally {
    creatingAPIKey.value = false
  }
}

async function copyAPIKey() {
  if (!createdRawKey.value) return
  try {
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(createdRawKey.value)
        copiedAPIKey.value = true
        ElMessage.success('API Key 已复制到剪贴板')
        return
      } catch {
        // Fallback to execCommand in restricted/embedded webviews
      }
    }
    const textarea = document.createElement('textarea')
    textarea.value = createdRawKey.value
    textarea.setAttribute('readonly', '')
    textarea.style.position = 'fixed'
    textarea.style.opacity = '0'
    document.body.appendChild(textarea)
    textarea.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(textarea)
    if (!ok) throw new Error('execCommand copy failed')
    copiedAPIKey.value = true
    ElMessage.success('API Key 已复制到剪贴板')
  } catch {
    ElMessage.error('复制失败，请手动选中复制')
  }
}

async function confirmDeleteAPIKey(row: any) {
  const createdAt = row.created_at ? new Date(row.created_at).toLocaleString() : '-'
  const msg = [
    `名称：${row.name || '-'}`,
    `密钥前缀：${row.key_prefix || '-'}`,
    `所属组织：${row.org_name || '-'}`,
    `创建时间：${createdAt}`,
    '',
    '吊销后该 Key 将立即永久失效且无法恢复，使用此 Key 的第三方系统会立刻收到 401 拒绝访问。',
  ].join('\n')
  try {
    await ElMessageBox.confirm(msg, '确认吊销 API Key', {
      type: 'warning',
      confirmButtonText: '确认吊销',
      cancelButtonText: '取消',
      confirmButtonClass: 'el-button--danger',
      dangerouslyUseHTMLString: false,
    })
    await deleteAPIKey(row.id)
  } catch (err: any) {
    if (err === 'cancel' || err === 'close') return
    throw err
  }
}

async function deleteAPIKey(id: number) {
  await http.delete(`/api-keys/${id}`)
  ElMessage.success('已吊销')
  await loadAll()
}

async function saveSettings() {
  await http.put('/settings', {
    auto_onboard: settingsForm.auto_onboard,
    provider: 'tianditu',
    tianditu_token: settingsForm.tianditu_token,
  })
  await auth.fetchPublicConfig()
  ElMessage.success('系统配置已更新')
  await loadAll()
}

onMounted(loadAll)
</script>

<style scoped>
.tab-bar {
  display: flex;
  align-items: center;
}

.api-key-result {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: 6px;
}

.api-key-value {
  font-family: monospace;
  font-size: 13px;
  word-break: break-all;
  user-select: all;
  flex: 1;
}
</style>
