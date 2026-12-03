<template>
  <el-container class="layout-root">
    <el-aside width="224px" class="layout-aside">
      <div class="brand">
        <div class="brand-logo">YL</div>
        <div>
          <div class="brand-title">驭浪智联 GPS</div>
          <div class="brand-sub">JT/T 808 管理平台</div>
        </div>
      </div>

      <el-menu
        :default-active="route.path"
        router
        background-color="#0f172a"
        text-color="#cbd5e1"
        active-text-color="#60a5fa"
        class="side-menu"
      >
        <el-menu-item v-if="auth.hasPerm('location:read')" index="/monitor">
          <el-icon><Location /></el-icon>
          <span>实时监控</span>
        </el-menu-item>
        <el-menu-item v-if="auth.hasPerm('trajectory:read')" index="/trajectory">
          <el-icon><Guide /></el-icon>
          <span>轨迹查询回放</span>
        </el-menu-item>
        <el-menu-item v-if="auth.hasPerm('device:read')" index="/devices">
          <el-icon><Van /></el-icon>
          <span>设备管理</span>
        </el-menu-item>
        <el-menu-item v-if="auth.hasPerm('geofence:read')" index="/geofences">
          <el-icon><Aim /></el-icon>
          <span>电子围栏</span>
        </el-menu-item>
        <el-menu-item v-if="auth.hasPerm('alarm:read')" index="/alarms">
          <el-icon><Bell /></el-icon>
          <span>告警中心</span>
        </el-menu-item>
        <el-menu-item v-if="auth.hasPerm('device:read')" index="/commands">
          <el-icon><Promotion /></el-icon>
          <span>指令日志</span>
        </el-menu-item>
        <el-menu-item v-if="auth.hasPerm('simulator:use')" index="/simulator">
          <el-icon><Cpu /></el-icon>
          <span>模拟终端</span>
        </el-menu-item>
        <el-menu-item
          v-if="auth.hasPerm('org:read') || auth.hasPerm('user:read') || auth.hasPerm('role:read') || auth.hasPerm('apikey:manage') || auth.user?.is_super_admin"
          index="/system"
        >
          <el-icon><Setting /></el-icon>
          <span>组织与权限</span>
        </el-menu-item>
      </el-menu>

      <div class="aside-footer">
        <a href="/docs" target="_blank" class="docs-link">
          <el-icon><Document /></el-icon>
          <span>OpenAPI 接口文档</span>
        </a>
      </div>
    </el-aside>

    <el-container>
      <el-header class="layout-header">
        <div class="header-left">
          <span class="page-title">{{ route.meta.title || '控制台' }}</span>
          <el-tag size="small" type="info" effect="plain">
            组织：{{ auth.user?.org_name || '-' }}
          </el-tag>
          <el-tag size="small" :type="auth.autoOnboard ? 'success' : 'warning'" effect="light">
            {{ auth.autoOnboard ? '自动建档模式' : '严格白名单' }}
          </el-tag>
          <el-tag v-if="auth.mqttEnabled" size="small" type="primary" effect="light">
            MQTT 分发已启用
          </el-tag>
        </div>
        <div class="header-right">
          <el-dropdown @command="onUserCommand">
            <span class="user-trigger">
              <el-avatar :size="28" style="background:#2563eb">{{ (auth.user?.display_name || auth.user?.username || 'A').slice(0, 1).toUpperCase() }}</el-avatar>
              <span>{{ auth.user?.display_name || auth.user?.username }}</span>
              <el-icon><ArrowDown /></el-icon>
            </span>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="password">修改密码</el-dropdown-item>
                <el-dropdown-item divided command="logout">退出登录</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </el-header>

      <el-main class="layout-main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>

  <el-dialog v-model="pwdDialogVisible" title="修改密码" width="400px">
    <el-form :model="pwdForm" label-width="88px">
      <el-form-item label="原密码">
        <el-input v-model="pwdForm.old_password" type="password" show-password />
      </el-form-item>
      <el-form-item label="新密码">
        <el-input v-model="pwdForm.new_password" type="password" show-password />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="pwdDialogVisible = false">取消</el-button>
      <el-button type="primary" :loading="pwdLoading" @click="submitPassword">确认修改</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '@/stores/auth'
import http from '@/api/http'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const pwdDialogVisible = ref(false)
const pwdLoading = ref(false)
const pwdForm = reactive({ old_password: '', new_password: '' })

function onUserCommand(cmd: string) {
  if (cmd === 'logout') {
    auth.logout()
    router.push('/login')
  } else if (cmd === 'password') {
    pwdForm.old_password = ''
    pwdForm.new_password = ''
    pwdDialogVisible.value = true
  }
}

async function submitPassword() {
  if (!pwdForm.old_password || pwdForm.new_password.length < 6) {
    ElMessage.warning('请输入原密码，且新密码不少于6位')
    return
  }
  pwdLoading.value = true
  try {
    await http.post('/auth/password', pwdForm)
    ElMessage.success('密码修改成功')
    pwdDialogVisible.value = false
  } finally {
    pwdLoading.value = false
  }
}
</script>

<style scoped>
.layout-root {
  height: 100vh;
}
.layout-aside {
  background: #0f172a;
  color: #e2e8f0;
  display: flex;
  flex-direction: column;
  border-right: 1px solid #1e293b;
}
.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 18px 16px;
  border-bottom: 1px solid #1e293b;
}
.brand-logo {
  width: 36px;
  height: 36px;
  border-radius: 8px;
  background: linear-gradient(135deg, #2563eb, #0ea5e9);
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 700;
  color: #fff;
  font-size: 14px;
}
.brand-title {
  font-size: 15px;
  font-weight: 600;
  color: #f8fafc;
}
.brand-sub {
  font-size: 11px;
  color: #94a3b8;
}
.side-menu {
  border-right: none;
  flex: 1;
  overflow-y: auto;
}
.aside-footer {
  padding: 12px 16px;
  border-top: 1px solid #1e293b;
}
.docs-link {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #94a3b8;
  text-decoration: none;
  font-size: 13px;
}
.docs-link:hover {
  color: #60a5fa;
}
.layout-header {
  background: #fff;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 54px;
  padding: 0 20px;
}
.header-left {
  display: flex;
  align-items: center;
  gap: 10px;
}
.page-title {
  font-size: 16px;
  font-weight: 600;
  margin-right: 6px;
}
.user-trigger {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  color: #334155;
  font-size: 14px;
}
.layout-main {
  padding: 14px;
  background: #f1f5f9;
  overflow-y: auto;
}
</style>
