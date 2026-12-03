import { ElMessageBox } from 'element-plus'
import type { Router } from 'vue-router'

interface VersionManifest {
  version?: string
  built_at?: string
}

const CHECK_DEBOUNCE_MS = 5_000
const POLL_INTERVAL_MS = 60_000
const AUTO_RELOAD_DELAY_MS = 3_000
const RELOAD_LOOP_GUARD_MS = 10_000
const LAST_RELOAD_KEY = 'yulang_last_update_reload_at'

let initialized = false
let inFlight = false
let lastCheckAt = 0
let promptShown = false
let reloadTimer: number | null = null

function executeReload() {
  if (reloadTimer !== null) {
    window.clearTimeout(reloadTimer)
    reloadTimer = null
  }
  try {
    sessionStorage.setItem(LAST_RELOAD_KEY, String(Date.now()))
  } catch {
    // ignore storage restriction
  }
  window.location.reload()
}

function recentlyReloaded(): boolean {
  try {
    const raw = sessionStorage.getItem(LAST_RELOAD_KEY)
    const ts = raw ? Number(raw) : 0
    return ts > 0 && Date.now() - ts < RELOAD_LOOP_GUARD_MS
  } catch {
    return false
  }
}

export function promptAndReload(fromChunkError = false) {
  if (promptShown) return
  promptShown = true

  const skipAutoTimer = fromChunkError && recentlyReloaded()
  if (!skipAutoTimer) {
    reloadTimer = window.setTimeout(executeReload, AUTO_RELOAD_DELAY_MS)
  }

  const msg = skipAutoTimer
    ? '检测到平台资源版本已更新，请点击「立即刷新」重新加载页面。'
    : '检测到平台已发布新版本，页面将在 3 秒后自动刷新以加载最新内容。'

  void ElMessageBox.alert(msg, '平台有新版本更新', {
    confirmButtonText: '立即刷新',
    type: 'info',
    showClose: false,
    closeOnClickModal: false,
    closeOnPressEscape: false,
  })
    .then(() => {
      executeReload()
    })
    .catch(() => {
      executeReload()
    })
}

export async function checkForAppUpdate(force = false) {
  if (__APP_BUILD_VERSION__ === 'dev' || promptShown || inFlight) {
    return
  }
  const now = Date.now()
  if (!force && now - lastCheckAt < CHECK_DEBOUNCE_MS) {
    return
  }
  inFlight = true
  lastCheckAt = now
  try {
    const res = await fetch(`/version.json?t=${now}`, {
      cache: 'no-store',
      headers: { 'Cache-Control': 'no-cache' },
    })
    if (!res.ok) return
    const data = (await res.json()) as VersionManifest
    if (data?.version && data.version !== 'dev' && data.version !== __APP_BUILD_VERSION__) {
      promptAndReload(false)
    }
  } catch {
    // ignore transient network failures (offline / container restarting)
  } finally {
    inFlight = false
  }
}

export function setupVersionChecker(router: Router) {
  if (initialized || __APP_BUILD_VERSION__ === 'dev') {
    return
  }
  initialized = true

  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') {
      void checkForAppUpdate(true)
    }
  })

  window.addEventListener('focus', () => {
    void checkForAppUpdate(false)
  })

  window.addEventListener('pageshow', (ev) => {
    if (ev.persisted) {
      void checkForAppUpdate(true)
    }
  })

  window.setInterval(() => {
    if (document.visibilityState === 'visible') {
      void checkForAppUpdate(false)
    }
  }, POLL_INTERVAL_MS)

  window.addEventListener('vite:preloadError', (ev) => {
    ev.preventDefault()
    promptAndReload(true)
  })

  router.onError((err) => {
    const text = String(err || '')
    if (/Failed to fetch dynamically imported module|Importing a module script failed|Loading chunk/i.test(text)) {
      promptAndReload(true)
    }
  })
}
