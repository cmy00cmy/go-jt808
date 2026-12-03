import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import MainLayout from '@/layouts/MainLayout.vue'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/LoginView.vue'),
      meta: { title: '登录', public: true },
    },
    {
      path: '/',
      component: MainLayout,
      redirect: '/monitor',
      children: [
        {
          path: '/monitor',
          name: 'monitor',
          component: () => import('@/views/MonitorView.vue'),
          meta: { title: '实时位置监控' },
        },
        {
          path: '/trajectory',
          name: 'trajectory',
          component: () => import('@/views/TrajectoryView.vue'),
          meta: { title: '历史轨迹查询与回放' },
        },
        {
          path: '/devices',
          name: 'devices',
          component: () => import('@/views/DevicesView.vue'),
          meta: { title: '设备管理' },
        },
        {
          path: '/geofences',
          name: 'geofences',
          component: () => import('@/views/GeofencesView.vue'),
          meta: { title: 'PostGIS 电子围栏' },
        },
        {
          path: '/alarms',
          name: 'alarms',
          component: () => import('@/views/AlarmsView.vue'),
          meta: { title: '告警中心' },
        },
        {
          path: '/commands',
          name: 'commands',
          component: () => import('@/views/CommandsView.vue'),
          meta: { title: '平台指令日志' },
        },
        {
          path: '/simulator',
          name: 'simulator',
          component: () => import('@/views/SimulatorView.vue'),
          meta: { title: '内置 JT808 模拟器' },
        },
        {
          path: '/system',
          name: 'system',
          component: () => import('@/views/SystemView.vue'),
          meta: { title: '组织架构与 RBAC 权限' },
        },
      ],
    },
  ],
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (to.meta.public) {
    return true
  }
  if (!auth.token) {
    return '/login'
  }
  if (!auth.user) {
    try {
      await auth.fetchMe()
    } catch {
      auth.logout()
      return '/login'
    }
  }
  return true
})

export default router
