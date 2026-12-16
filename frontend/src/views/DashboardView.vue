<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useSystemStore } from '@/stores/system'
import { useNetworkStore } from '@/stores/network'
import { apiRequest } from '@/services/api'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { confirmAction } from '@/composables/useConfirm'
import {
  computeVolumeBarWidth,
  computeVolumePercent,
  extractAdblockSummary,
  formatStorageKB,
  formatVolumePercent,
} from '@/utils/r3p'

const system = useSystemStore()
const network = useNetworkStore()
const prefs = useUiPreferences()
const { t } = prefs

interface ServiceItem {
  name: string
  running: boolean
  enabled: boolean
  pid: number
  memory_kb: number
  description: string
}

interface RadioItem {
  device: string
  band: string
  chip: string
  enabled: boolean
  ssid: string
  channel: string
  htmode: string
  encryption: string
}

interface DiskVolume {
  device: string
  mount_point: string
  label: string
  total_kb: number
  used_kb: number
  avail_kb: number
  percent: number
}

const services = ref<ServiceItem[]>([])
const radios = ref<RadioItem[]>([])
const volumes = ref<DiskVolume[]>([])
const recentLogs = ref<string[]>([])
const clearingLogs = ref(false)
const glassTab = ref<'clients' | 'logs'>('clients')
const bigsurTab = ref<'clients' | 'services' | 'logs'>('clients')
const liquidTab = ref<'clients' | 'logs'>('clients')

const quickActions = [
  { to: '/system', icon: '⚙', tone: 'slate', label: 'Hệ thống', iconPath: 'M9 3v2m6-2v2M9 19v2m6-2v2M5 9H3m2 6H3m18-6h-2m2 6h-2M7 19h10a2 2 0 002-2V7a2 2 0 00-2-2H7a2 2 0 00-2 2v10a2 2 0 002 2zM9 9h6v6H9V9z' },
  { to: '/access', icon: '👤', tone: 'violet', label: 'Tài khoản', iconPath: 'M15 7a2 2 0 012 2m4 0a6 6 0 01-7.743 5.743L11 17H9v2H7v2H4a1 1 0 01-1-1v-2.586a1 1 0 01.293-.707l5.964-5.964A6 6 0 1121 9z' },
  { to: '/firewall', icon: '🛡', tone: 'amber', label: 'Tường lửa', iconPath: 'M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z' },
  { to: '/ai', icon: '✨', tone: 'indigo', label: 'AI & Telegram', iconPath: 'M9.75 17L9 20l-1 1h8l-1-1-.75-3M3 13h18M5 17h14a2 2 0 002-2V5a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z' },
  { to: '/downloads', icon: '⬇', tone: 'sky', label: 'Tải xuống', iconPath: 'M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4' },
  { to: '/apps', icon: '🧩', tone: 'emerald', label: 'Ứng dụng', iconPath: 'M4 5a1 1 0 011-1h14a1 1 0 011 1v2a1 1 0 01-1 1H5a1 1 0 01-1-1V5zM4 13a1 1 0 011-1h6a1 1 0 011 1v6a1 1 0 01-1 1H5a1 1 0 01-1-1v-6zM16 13a1 1 0 011-1h2a1 1 0 011 1v6a1 1 0 01-1 1h-2a1 1 0 01-1-1v-6z' },
] as const

const adblockEnabled = ref(false)
const adblockRules = ref(0)
const adblockBlocked = ref(0)
const dashboardError = ref('')

const glassGreeting = computed(() => {
  const hour = new Date().getHours()
  if (hour < 11) return 'Chào buổi sáng'
  if (hour < 18) return 'Chào buổi chiều'
  return 'Chào buổi tối'
})

const glassDateLabel = computed(() =>
  new Intl.DateTimeFormat('vi-VN', { weekday: 'long', day: '2-digit', month: '2-digit', year: 'numeric' }).format(new Date()),
)

const idleTimeoutMins = ref(10)
const settingStandby = ref(false)

const cpuTempItem = computed(() => {
  return system.temperatures.find(t => t.zone === 'soc') || {
    zone: 'soc',
    type: 'CPU / Bo mạch',
    temp_celsius: system.temp || 0,
    status: '—',
  }
})

const diskTempItem = computed(() => {
  return system.temperatures.find(t => t.zone === 'usb_disk') || null
})

async function triggerStandbyNow() {
  const confirmed = await confirmAction({
    title: 'Cho ổ cứng USB nghỉ',
    message: 'Ổ cứng USB sẽ chuyển sang chế độ nghỉ. Các bản ghi đang chạy có thể bị ảnh hưởng. Tiếp tục?',
    confirmLabel: 'Cho nghỉ',
    danger: true,
  })
  if (!confirmed) return
  settingStandby.value = true
  try {
    const res = await apiRequest<{ message: string }>('/usb/standby', {
      method: 'POST',
      body: JSON.stringify({ action: 'standby_now' }),
    })
    actionNotice.value = res?.message || 'Đã kích hoạt chế độ nghỉ cho ổ cứng USB!'
    await refreshDashboard(true)
    setTimeout(() => { actionNotice.value = null }, 3000)
  } catch (err: any) {
    actionNotice.value = 'Lỗi chuyển chế độ nghỉ: ' + (err?.message || err)
    setTimeout(() => { actionNotice.value = null }, 3500)
  } finally {
    settingStandby.value = false
  }
}

async function updateIdleTimeout(val: number) {
  settingStandby.value = true
  idleTimeoutMins.value = val
  try {
    const res = await apiRequest<{ message: string }>('/usb/standby', {
      method: 'POST',
      body: JSON.stringify({ action: 'set_timeout', minutes: val }),
    })
    actionNotice.value = res?.message || `Thời gian nghỉ tự động: ${val} phút`
    setTimeout(() => { actionNotice.value = null }, 3000)
  } catch (err: any) {
    actionNotice.value = 'Lỗi lưu: ' + (err?.message || err)
    setTimeout(() => { actionNotice.value = null }, 3500)
  } finally {
    settingStandby.value = false
  }
}

async function fetchIdleTimeout() {
  try {
    const res = await apiRequest<{ enabled: boolean; minutes: number }>('/usb/standby')
    if (res) {
      idleTimeoutMins.value = res.enabled ? (res.minutes || 10) : 0
    }
  } catch {
    // ignore
  }
}

const clearLogs = async () => {
  const confirmed = await confirmAction({
    title: 'Xóa nhật ký hệ thống',
    message: 'Xóa sạch toàn bộ bộ đệm nhật ký hệ thống (logread & dmesg)? Thao tác này không thể hoàn tác.',
    confirmLabel: 'Xóa log',
    danger: true,
  })
  if (!confirmed) return
  clearingLogs.value = true
  try {
    await apiRequest('/logs', { method: 'DELETE' })
    recentLogs.value = []
    actionNotice.value = 'Đã xóa sạch nhật ký hệ thống!'
    setTimeout(() => { actionNotice.value = null }, 2500)
  } catch (err: any) {
    actionNotice.value = 'Lỗi: ' + (err?.message || err)
    setTimeout(() => { actionNotice.value = null }, 3500)
  } finally {
    clearingLogs.value = false
  }
}

const loading = ref(false)
const actionNotice = ref<string | null>(null)

// Realtime Graph Histories (unified across CPU, RAM, WAN)
const cpuHistory = ref<number[]>([])
const ramHistory = ref<number[]>([])
const rxHistory = ref<number[]>([])
const txHistory = ref<number[]>([])

let pollTimer: ReturnType<typeof setInterval> | null = null

const overlayVol = computed(() => {
  return volumes.value.find((v) => v.mount_point === '/overlay' || (v.device && v.device.includes('overlay'))) ||
         volumes.value.find((v) => v.mount_point === '/') ||
         null
})
const usbHddVol = computed(() => volumes.value.find((v) => v.mount_point === '/mnt/sda1' || v.mount_point.startsWith('/mnt/sd')))

const overlayPercent = computed(() => Math.round(computeVolumePercent(overlayVol.value)))
const overlayPercentLabel = computed(() => formatVolumePercent(overlayVol.value))
const overlayBarWidth = computed(() => computeVolumeBarWidth(overlayVol.value))
const overlayCapacityText = computed(() => {
  const v = overlayVol.value
  if (!v) return '—'
  return `${formatStorageKB(v.used_kb)} / ${formatStorageKB(v.total_kb)} · ${formatStorageKB(v.avail_kb)} trống`
})

const usbHddPercent = computed(() => Math.round(computeVolumePercent(usbHddVol.value)))
const usbPercentLabel = computed(() => formatVolumePercent(usbHddVol.value))
const usbBarWidth = computed(() => computeVolumeBarWidth(usbHddVol.value))
const usbCapacityText = computed(() => {
  const v = usbHddVol.value
  if (!v) return 'Chưa gắn USB'
  return `${formatStorageKB(v.used_kb)} / ${formatStorageKB(v.total_kb)} · ${formatStorageKB(v.avail_kb)} trống`
})

const activeWanStats = computed(() => {
  const ifaceName = system.internet?.wan_iface
  if (ifaceName) {
    const found = network.interfaces.find((i) => i.name === ifaceName)
    if (found) return found
  }
  return network.wanIface || network.interfaces.find((i) => i.name === 'br-lan')
})

const totalRxRate = computed(() => activeWanStats.value?.rxRate || network.totalRxRate || 0)
const totalTxRate = computed(() => activeWanStats.value?.txRate || network.totalTxRate || 0)

const netChartMax = computed(() => Math.max(80, ...rxHistory.value, ...txHistory.value) * 1.15)

function pushTelemetryPoint() {
  const currentCpu = Math.round(system.cpu || 0)
  cpuHistory.value.push(currentCpu)
  if (cpuHistory.value.length > 28) cpuHistory.value.shift()

  const currentRam = Math.round(system.ram || 0)
  ramHistory.value.push(currentRam)
  if (ramHistory.value.length > 28) ramHistory.value.shift()

  const currentRxKb = Math.round(totalRxRate.value / 1024)
  rxHistory.value.push(currentRxKb)
  if (rxHistory.value.length > 28) rxHistory.value.shift()

  const currentTxKb = Math.round(totalTxRate.value / 1024)
  txHistory.value.push(currentTxKb)
  if (txHistory.value.length > 28) txHistory.value.shift()
}

function formatRate(bytesPerSec: number): string {
  if (!bytesPerSec || bytesPerSec < 1024) return `${Math.round(bytesPerSec || 0)} B/s`
  if (bytesPerSec < 1024 * 1024) return `${(bytesPerSec / 1024).toFixed(1)} KB/s`
  return `${(bytesPerSec / (1024 * 1024)).toFixed(2)} MB/s`
}

function formatMB(kb: number | undefined): string {
  if (!kb) return '0 MB'
  if (kb > 1024 * 1024) return `${(kb / (1024 * 1024)).toFixed(1)} GB`
  return `${(kb / 1024).toFixed(1)} MB`
}

function generatePoints(data: number[], maxVal = 100, width = 300, height = 46): string {
  if (!data.length) return ''
  if (data.length === 1) {
    const clamped = Math.max(0, Math.min(maxVal, data[0] ?? 0))
    const y = (height - (clamped / maxVal) * (height - 4) - 2).toFixed(1)
    return `0,${y} ${width},${y}`
  }
  const step = width / (data.length - 1)
  return data
    .map((val, idx) => {
      const x = (idx * step).toFixed(1)
      const clamped = Math.max(0, Math.min(maxVal, val))
      const y = (height - (clamped / maxVal) * (height - 4) - 2).toFixed(1)
      return `${x},${y}`
    })
    .join(' ')
}

function generateAreaPath(data: number[], maxVal = 100, width = 300, height = 46): string {
  if (!data.length) return ''
  const pts = generatePoints(data, maxVal, width, height)
  return `M 0,${height} L ${pts} L ${width},${height} Z`
}

async function refreshDashboard(silent = false) {
  if (silent && document.hidden) return
  if (!silent) loading.value = true
  dashboardError.value = ''
  try {
    const tasks: Promise<unknown>[] = [
      apiRequest<{ services: ServiceItem[] }>('/services/all').then((r) => {
        if (r?.services) services.value = r.services
      }),
      apiRequest<{ radios: RadioItem[] }>('/wireless').then((r) => {
        if (r?.radios) radios.value = r.radios
      }),
      apiRequest<{ volumes: DiskVolume[] }>('/nas').then((r) => {
        if (r?.volumes) volumes.value = r.volumes
      }),
      apiRequest<{ lines: string[] }>('/logs').then((r) => {
        if (r?.lines) recentLogs.value = r.lines.slice().reverse().slice(0, 30)
      }),
      apiRequest<Record<string, unknown>>('/adblock').then((r) => {
        const summary = extractAdblockSummary(r as Parameters<typeof extractAdblockSummary>[0])
        adblockEnabled.value = summary.enabled
        adblockRules.value = summary.activeRules
        adblockBlocked.value = summary.blockedHits
      }),
      system.refresh(),
      network.refreshInterfaces(),
      network.refreshClients(),
    ]
    const results = await Promise.allSettled(tasks)
    const failed = results.filter((result): result is PromiseRejectedResult => result.status === 'rejected')
    const reason = failed[0]?.reason
    if (failed.length > 0) {
      dashboardError.value = `Không tải được đầy đủ dữ liệu (${failed.length}/${results.length}): ${
        reason instanceof Error ? reason.message : 'kiểm tra kết nối tới router'
      }`
    } else if (system.error || network.error) {
      dashboardError.value = system.error || network.error || ''
    }
    pushTelemetryPoint()
  } finally {
    if (!silent) loading.value = false
  }
}

async function flushCache() {
  try {
    actionNotice.value = 'Đang giải phóng pagecache, dentries & inodes…'
    await apiRequest('/system/drop-caches', { method: 'POST' })
    await system.refresh()
    actionNotice.value = 'Đã giải phóng bộ đệm RAM hệ thống!'
    setTimeout(() => { actionNotice.value = null }, 3000)
  } catch (err: any) {
    actionNotice.value = `Lỗi: ${err?.message || err}`
    setTimeout(() => { actionNotice.value = null }, 3500)
  }
}

async function quickServiceRestart(name: string) {
  const confirmed = await confirmAction({
    title: 'Khởi động lại dịch vụ',
    message: `Khởi động lại dịch vụ "${name}"? Dịch vụ sẽ tạm gián đoạn trong vài giây.`,
    confirmLabel: 'Khởi động lại',
    danger: true,
  })
  if (!confirmed) return
  try {
    actionNotice.value = `Đang khởi động lại dịch vụ ${name}…`
    await apiRequest('/services/control', {
      method: 'POST',
      body: JSON.stringify({ service: name, name, action: 'restart' }),
    })
    actionNotice.value = `Dịch vụ ${name} đã khởi động lại!`
    await refreshDashboard(true)
    setTimeout(() => { actionNotice.value = null }, 3000)
  } catch (err: any) {
    actionNotice.value = `Lỗi: ${err?.message || err}`
    setTimeout(() => { actionNotice.value = null }, 3500)
  }
}

function handleVisibilityChange() {
  if (!document.hidden) {
    void refreshDashboard(true)
  }
}

watch(
  () => system.lastUpdate,
  () => {
    pushTelemetryPoint()
  },
)

onMounted(() => {
  void refreshDashboard(false)
  void fetchIdleTimeout()
  document.addEventListener('visibilitychange', handleVisibilityChange)
  pollTimer = setInterval(() => {
    void refreshDashboard(true)
  }, 15_000)
})

onUnmounted(() => {
  document.removeEventListener('visibilitychange', handleVisibilityChange)
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<template>
  <div v-if="prefs.state.uiInterface === 'basic'" class="view-shell dashboard-shell h-full overflow-y-auto p-2 flex flex-col gap-2">
    <!-- Toast Notice -->
    <div
      v-if="actionNotice"
      class="r3p-toast"
      :class="actionNotice.includes('Lỗi') || actionNotice.includes('Thất bại') ? 'r3p-toast-error' : 'r3p-toast-success'"
     role="status" aria-live="polite">
      <span class="r3p-toast-text">{{ actionNotice }}</span>
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="actionNotice = null">✕</button>
    </div>

    <!-- Compact System Telemetry Header -->
    <div class="shrink-0 flex flex-wrap items-center justify-between gap-2 bg-[var(--bg-surface)] border rounded-xl px-3 py-2 text-xs" style="border-color: var(--border-subtle)">
      <div class="flex items-center gap-2 min-w-0">
        <span
          class="w-2 h-2 rounded-full shrink-0"
          :class="system.connected ? 'bg-emerald-400' : 'bg-red-400'"
          :aria-label="system.connected ? 'Dữ liệu trực tiếp đang kết nối' : 'Mất kết nối dữ liệu trực tiếp'"
          role="img"
        ></span>
        <span class="font-bold text-gray-100 truncate">{{ system.hostname || 'R3P-Router' }}</span>
        <span class="text-gray-500">·</span>
        <span class="mono text-sky-400 font-semibold">{{ system.hardware || '—' }}</span>
        <span class="text-gray-500 hidden sm:inline">·</span>
        <span class="text-purple-300 mono hidden sm:inline">Linux {{ system.kernel || '—' }}</span>
        <span class="text-gray-500 hidden md:inline">·</span>
        <span class="mono text-gray-400 hidden md:inline">Thời gian hoạt động: {{ Math.floor((system.uptime || 0) / 86400) }}d {{ Math.floor(((system.uptime || 0) % 86400) / 3600) }}h</span>
      </div>
      <div class="flex items-center gap-1.5 shrink-0">
        <span class="mono text-gray-400 text-[11px] pr-1">Tải: <b class="text-sky-300">{{ system.loadAvg[0] !== undefined ? system.loadAvg[0].toFixed(2) : '0.00' }}</b></span>
        <button type="button" class="btn-secondary text-[11px] py-0.5 px-2 rounded cursor-pointer" @click="flushCache">
          {{ t('dash_flush_cache') }}
        </button>
        <button type="button" class="btn-primary text-[11px] py-0.5 px-2.5 rounded min-w-[70px] cursor-pointer" :disabled="loading" @click="refreshDashboard(false)">
          {{ loading ? '…' : 'Đồng Bộ ↻' }}
        </button>
      </div>
    </div>

    <div
      v-if="dashboardError"
      class="shrink-0 flex flex-wrap items-center justify-between gap-2 rounded-xl px-3 py-2 text-xs"
      style="background: var(--danger-bg); border: 1px solid var(--danger-border); color: var(--accent-danger)"
      role="alert"
    >
      <span class="min-w-0 break-words">{{ dashboardError }}</span>
      <button type="button" class="btn-secondary text-[11px] py-1 px-2.5" @click="refreshDashboard(false)">Thử lại</button>
    </div>

    <!-- ROW 1: 4 COMPACT TELEMETRY GAUGES -->
    <div class="shrink-0 grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-2">
      <!-- 1. CPU Load & Sparkline -->
      <div class="surface-panel p-2.5 flex flex-col justify-between">
        <div class="flex items-center justify-between text-xs mb-1">
          <div class="flex items-center gap-1.5">
            <span class="text-sky-400 font-bold uppercase tracking-wider text-[11px]">Tải CPU</span>
            <span class="text-[10px] mono px-1 py-0.2 rounded bg-sky-950/60 text-sky-300 border border-sky-500/20">
              {{ cpuTempItem.temp_celsius > 0 ? `${cpuTempItem.temp_celsius.toFixed(0)}°C` : '—' }}
            </span>
          </div>
          <span class="mono font-bold text-sky-300 text-sm">{{ (system.cpu || 0).toFixed(1) }}%</span>
        </div>

        <div class="h-11 w-full relative my-0.5 overflow-hidden rounded bg-black/50 border border-white/5">
          <svg
            class="w-full h-full"
            viewBox="0 0 300 46"
            preserveAspectRatio="none"
            role="img"
            :aria-label="`Biểu đồ tải CPU hiện tại ${(system.cpu || 0).toFixed(1)}%`"
          >
            <defs>
              <linearGradient id="cpuGrad2" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#38bdf8" stop-opacity="0.35" />
                <stop offset="100%" stop-color="#38bdf8" stop-opacity="0.0" />
              </linearGradient>
            </defs>
            <path :d="generateAreaPath(cpuHistory, 100, 300, 46)" fill="url(#cpuGrad2)" />
            <polyline
              :points="generatePoints(cpuHistory, 100, 300, 46)"
              fill="none"
              stroke="#38bdf8"
              stroke-width="2"
              stroke-linecap="round"
            />
          </svg>
        </div>

        <div class="flex items-center justify-between text-[11px] text-gray-400 mono pt-1 border-t border-white/5">
          <span>Tải: {{ system.loadAvg[0] !== undefined ? system.loadAvg[0].toFixed(2) : '0.00' }}</span>
          <span class="text-emerald-400">Kiến trúc: {{ system.arch || '—' }}</span>
        </div>
      </div>

      <!-- 2. Bandwidth Traffic In/Out -->
      <div class="surface-panel p-2.5 flex flex-col justify-between">
        <div class="flex items-center justify-between text-xs mb-1">
          <span class="font-bold text-emerald-400 uppercase tracking-wider text-[11px]">Băng Thông WAN</span>
          <span class="mono text-[11px] text-gray-300">
            <span class="text-emerald-400 font-bold">↓ {{ formatRate(totalRxRate) }}</span>
            <span class="text-gray-500 mx-1">·</span>
            <span class="text-sky-400 font-bold">↑ {{ formatRate(totalTxRate) }}</span>
          </span>
        </div>

        <div class="h-11 w-full relative my-0.5 overflow-hidden rounded bg-black/50 border border-white/5">
          <svg
            class="w-full h-full"
            viewBox="0 0 300 46"
            preserveAspectRatio="none"
            role="img"
            :aria-label="`Biểu đồ băng thông WAN: tải xuống ${formatRate(totalRxRate)}, tải lên ${formatRate(totalTxRate)}`"
          >
            <defs>
              <linearGradient id="rxGrad2" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#34d399" stop-opacity="0.35" />
                <stop offset="100%" stop-color="#34d399" stop-opacity="0.0" />
              </linearGradient>
            </defs>
            <path :d="generateAreaPath(rxHistory, netChartMax, 300, 46)" fill="url(#rxGrad2)" />
            <polyline
              :points="generatePoints(rxHistory, netChartMax, 300, 46)"
              fill="none"
              stroke="#34d399"
              stroke-width="2"
              stroke-linecap="round"
            />
            <polyline
              :points="generatePoints(txHistory, netChartMax, 300, 46)"
              fill="none"
              stroke="#38bdf8"
              stroke-width="1.5"
              stroke-dasharray="3,3"
            />
          </svg>
        </div>

        <div class="flex items-center justify-between text-[11px] mono pt-1 border-t border-white/5 text-gray-400">
          <span>Tải xuống (RX): <b class="text-emerald-300">{{ formatMB(Math.round(network.totalRx / 1024)) }}</b></span>
          <span>Tải lên (TX): <b class="text-sky-300">{{ formatMB(Math.round(network.totalTx / 1024)) }}</b></span>
        </div>
      </div>

      <!-- 3. RAM Memory Gauge -->
      <div class="surface-panel p-2.5 flex flex-col justify-between">
        <div class="flex items-center justify-between text-xs mb-1">
          <span class="font-bold text-amber-300 uppercase tracking-wider text-[11px]">RAM ({{ system.ramTotal || 512 }} MB)</span>
          <span class="mono font-bold text-amber-400 text-xs">{{ (system.ram || 0).toFixed(0) }}% Dùng</span>
        </div>

        <div class="flex items-center gap-2.5 my-1">
          <!-- Compact ring gauge -->
          <div class="relative w-11 h-11 shrink-0 flex items-center justify-center">
            <svg
              class="w-full h-full -rotate-90"
              viewBox="0 0 36 36"
              role="img"
              :aria-label="`Mức sử dụng RAM hiện tại ${(system.ram || 0).toFixed(0)}%`"
            >
              <path class="text-white/10" stroke-width="4" stroke="currentColor" fill="none" d="M18 2.0845 a 15.9155 15.9155 0 0 1 0 31.831 a 15.9155 15.9155 0 0 1 0 -31.831" />
              <path
                class="text-amber-400 transition-all duration-500 ease-out"
                stroke-width="4"
                :stroke-dasharray="`${Math.min(100, system.ram || 0)}, 100`"
                stroke-linecap="round"
                stroke="currentColor"
                fill="none"
                d="M18 2.0845 a 15.9155 15.9155 0 0 1 0 31.831 a 15.9155 15.9155 0 0 1 0 -31.831"
              />
            </svg>
            <span class="absolute text-[10.5px] font-bold text-amber-300 mono">{{ (system.ram || 0).toFixed(0) }}%</span>
          </div>

          <div class="flex-1 space-y-0.5 text-[11px] mono">
            <div class="flex justify-between">
              <span class="text-gray-400">Đang dùng:</span>
              <span class="text-gray-100 font-bold">{{ (system.ramUsed || 0).toFixed(0) }} MB</span>
            </div>
            <div class="flex justify-between">
              <span class="text-gray-400">Khả dụng:</span>
              <span class="text-emerald-400 font-bold">{{ system.ramTotal ? `${Math.max(0, system.ramTotal - (system.ramUsed || 0)).toFixed(0)} MB` : '—' }}</span>
            </div>
            <div class="flex justify-between text-gray-500 text-[10px]">
              <span>Phân bổ HĐH:</span>
              <span>{{ system.ramPhysical || 512 }}MB DDR3</span>
            </div>
          </div>
        </div>

        <div class="flex items-center justify-between text-[11px] mono pt-1 border-t border-white/5 text-gray-400">
          <span>Phần cứng: <b class="text-amber-200">{{ system.ramPhysical || 512 }}MB DDR3</b></span>
          <span class="text-emerald-400 font-medium">Bộ đệm tối ưu</span>
        </div>
      </div>

      <!-- 4. Storage (NAND & USB 3.0) -->
      <div class="surface-panel p-2.5 flex flex-col justify-between">
        <div class="flex items-center justify-between text-xs mb-1">
          <span class="font-bold text-purple-300 uppercase tracking-wider text-[11px]">Ổ Đĩa & Lưu Trữ</span>
          <RouterLink to="/nas" class="text-[11px] text-sky-400 hover:underline mono font-semibold">Chi Tiết NAS →</RouterLink>
        </div>

        <div class="space-y-1.5 my-1">
          <!-- NAND /overlay -->
          <div class="bg-black/30 border border-white/5 rounded px-2 py-1 text-xs">
            <div class="flex items-center justify-between text-[11px] mb-0.5">
              <span class="font-bold text-gray-200">NAND (/overlay)</span>
              <span class="mono text-purple-300 text-[10.5px] font-bold">{{ overlayPercentLabel }} · {{ overlayVol ? `${formatStorageKB(overlayVol.used_kb)} / ${formatStorageKB(overlayVol.total_kb)}` : '—' }}</span>
            </div>
            <div class="w-full bg-black/50 h-1.5 rounded-full overflow-hidden">
              <div class="bg-purple-400 h-full rounded-full transition-all" :style="{ width: `${overlayBarWidth}%` }"></div>
            </div>
          </div>

          <!-- USB 3.0 HDD -->
          <div class="bg-black/30 border border-white/5 rounded px-2 py-1 text-xs">
            <div class="flex items-center justify-between text-[11px] mb-0.5">
              <div class="flex items-center gap-1.5">
                <span class="font-bold text-gray-200">USB 3.0 (/mnt/sda1)</span>
                <span
                  class="text-[9.5px] mono font-bold px-1 py-0.2 rounded"
                  :class="diskTempItem?.disk_state === 'standby' ? 'bg-purple-900/40 text-purple-300' : 'bg-emerald-900/40 text-emerald-300'"
                >
                  {{ diskTempItem?.disk_state === 'standby' ? '💤 Sleep' : (diskTempItem?.temp_celsius ? `${diskTempItem.temp_celsius.toFixed(0)}°C` : 'ext4') }}
                </span>
              </div>
              <span class="mono text-emerald-300 text-[10.5px] font-bold">{{ usbPercentLabel }} · {{ usbHddVol ? `${formatStorageKB(usbHddVol.used_kb)} / ${formatStorageKB(usbHddVol.total_kb)}` : 'Chưa gắn' }}</span>
            </div>
            <div class="w-full bg-black/50 h-1.5 rounded-full overflow-hidden">
              <div class="bg-emerald-400 h-full rounded-full transition-all" :style="{ width: `${usbBarWidth}%` }"></div>
            </div>
          </div>
        </div>

        <div class="flex items-center justify-between text-[10.5px] text-gray-400 pt-1 border-t border-white/5 mono">
          <button
            type="button"
            class="text-sky-400 hover:text-white transition-colors cursor-pointer font-bold"
            :disabled="settingStandby"
            @click="triggerStandbyNow"
          >
            💤 {{ settingStandby ? '…' : 'Sleep Ngay' }}
          </button>
          <div class="flex items-center gap-1">
            <span>Tự nghỉ:</span>
            <select
              :value="idleTimeoutMins"
              class="bg-black/80 text-emerald-400 font-bold rounded px-1 py-0.2 border border-white/10 text-[10px] cursor-pointer"
              :disabled="settingStandby"
              @change="updateIdleTimeout(Number(($event.target as HTMLSelectElement).value))" aria-label="Tự nghỉ:">
              <option :value="5" class="bg-gray-900 text-white">5p</option>
              <option :value="10" class="bg-gray-900 text-white">10p</option>
              <option :value="15" class="bg-gray-900 text-white">15p</option>
              <option :value="30" class="bg-gray-900 text-white">30p</option>
              <option :value="0" class="bg-gray-900 text-white">Tắt</option>
            </select>
          </div>
        </div>
      </div>
    </div>

    <!-- ROW 2: LIVE PORTS & WIRELESS, PROCD SERVICES, HARDWARE/ADBLOCK -->
    <div class="shrink-0 grid grid-cols-1 lg:grid-cols-3 gap-2">
      <!-- 1. Live Ports & Wireless Radios Matrix -->
      <div class="bg-[var(--bg-surface)] border border-white/10 rounded p-2.5 flex flex-col justify-between">
        <div class="flex items-center justify-between pb-1.5 mb-1.5 border-b border-white/10">
          <span class="font-bold text-gray-200 text-xs uppercase tracking-wider flex items-center gap-1.5">
            <span class="w-2 h-2 rounded-full bg-sky-400"></span>
            Cổng Mạng & Sóng Wi-Fi
          </span>
          <RouterLink to="/wireless" class="text-[11px] text-sky-400 hover:underline font-semibold">Wi-Fi / WWAN →</RouterLink>
        </div>

        <div class="space-y-1 text-xs">
          <!-- Physical & Virtual Interfaces Table -->
          <div
            v-for="iface in network.interfaces.filter(i => i.name !== 'lo').slice(0, 4)"
            :key="iface.name"
            class="flex items-center justify-between px-2 py-1 rounded bg-black/30 border border-white/5 text-[11.5px]"
          >
            <div class="flex items-center gap-2 min-w-0">
              <span class="font-bold text-gray-100 mono w-12">{{ iface.name }}</span>
              <span class="mono text-gray-400 text-[10.5px] truncate">
                {{ iface.ipv4 || (iface.type === 'lan' ? 'LAN Bridge' : 'Chưa có IP') }}
              </span>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <span class="mono text-gray-400 text-[10px] hidden sm:inline">
                ↓{{ formatMB(Math.round(iface.rxBytes / 1024)) }} ↑{{ formatMB(Math.round(iface.txBytes / 1024)) }}
              </span>
              <span class="text-[9.5px] font-bold px-1.5 py-0.2 rounded" :class="iface.up ? 'bg-emerald-950 text-emerald-300 border border-emerald-500/30' : 'bg-gray-800 text-gray-400'">
                {{ iface.up ? 'UP' : 'DOWN' }}
              </span>
            </div>
          </div>

          <!-- Radios 2.4G & 5G -->
          <div
            v-for="r in radios"
            :key="r.device"
            class="flex items-center justify-between px-2 py-1 rounded bg-black/30 border border-white/5 text-[11.5px]"
          >
            <div class="flex items-center gap-2 min-w-0">
              <span class="font-bold text-sky-300 mono w-12">{{ r.band }}</span>
              <span class="text-gray-200 text-[11px] truncate">SSID: <b class="text-white">{{ r.ssid || 'OpenWrt' }}</b></span>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <span class="mono text-gray-400 text-[10px]">CH {{ r.channel || 'Auto' }} · {{ r.htmode || 'VHT80' }}</span>
              <span class="text-[9.5px] font-bold px-1.5 py-0.2 rounded" :class="r.enabled ? 'bg-emerald-950 text-emerald-300 border border-emerald-500/30' : 'bg-amber-950 text-amber-300 border border-amber-500/30'">
                {{ r.enabled ? 'BẬT' : 'TẮT' }}
              </span>
            </div>
          </div>
        </div>
      </div>

      <!-- 2. Core Procd Services -->
      <div class="surface-panel p-2.5 flex flex-col justify-start gap-1">
        <div class="flex items-center justify-between pb-1.5 mb-1.5 border-b border-white/10">
          <span class="font-bold text-gray-200 text-xs uppercase tracking-wider flex items-center gap-1.5">
            <span class="w-2 h-2 rounded-full bg-emerald-400"></span>
            Tiến Trình Hệ Thống (Procd)
          </span>
          <span class="text-[11px] text-gray-400 font-semibold">{{ services.length }} Dịch vụ</span>
        </div>

        <div class="grid grid-cols-2 gap-1 text-xs">
          <div
            v-for="s in services.slice(0, 8)"
            :key="s.name"
            class="px-2 py-1 rounded bg-black/30 border border-white/5 flex items-center justify-between text-[11px]"
          >
            <div class="min-w-0 flex items-center gap-1.5">
              <span class="w-1.5 h-1.5 rounded-full shrink-0" :class="s.running ? 'bg-emerald-400' : 'bg-gray-500'"></span>
              <div class="truncate">
                <span class="mono font-bold text-gray-200 truncate">{{ s.name }}</span>
                <span class="mono text-[9.5px] text-gray-500 ml-1">{{ s.pid ? `PID ${s.pid}` : 'Off' }}</span>
              </div>
            </div>
            <button
              v-if="s.name !== 'r3p-api'"
              type="button"
              class="text-gray-400 hover:text-white text-[11px] px-1 py-0.2 rounded cursor-pointer transition-colors"
              title="Khởi động lại dịch vụ"
              @click="quickServiceRestart(s.name)"
            >
              ↻
            </button>
          </div>
        </div>
      </div>

      <!-- 3. Hardware Specs & AdBlock Shield -->
      <div class="surface-panel p-2.5 flex flex-col justify-between">
        <div class="flex items-center justify-between pb-1.5 mb-1.5 border-b border-white/10">
          <span class="font-bold text-gray-200 text-xs uppercase tracking-wider flex items-center gap-1.5">
            <span class="w-2 h-2 rounded-full bg-purple-400"></span>
            Phần Cứng & AdBlock Shield
          </span>
          <RouterLink to="/adblock" class="text-[11px] text-sky-400 hover:underline font-semibold">Cài Đặt →</RouterLink>
        </div>

        <!-- AdBlock Status Widget -->
        <div class="bg-black/30 border border-white/5 rounded px-2.5 py-1.5 mb-1.5 flex items-center justify-between text-xs">
          <div class="flex items-center gap-2">
            <span class="font-bold text-gray-200 text-[11.5px]">Lá Chắn DNS AdBlock</span>
            <span class="badge text-[10px]" :class="adblockEnabled ? 'badge-green' : 'badge-gray'">
              {{ adblockEnabled ? 'ĐANG BẬT' : 'ĐÃ TẮT' }}
            </span>
          </div>
          <span class="mono text-[11px] text-emerald-300 font-bold">
            {{ adblockRules.toLocaleString() }} quy tắc<template v-if="adblockBlocked > 0"> · {{ adblockBlocked.toLocaleString() }} đã chặn</template>
          </span>
        </div>

        <!-- Hardware Specs Matrix -->
        <div class="space-y-1 text-[11.5px] mono">
          <div class="flex justify-between py-0.5 border-b border-white/5">
            <span class="text-gray-400">Bo mạch:</span>
            <span class="text-gray-100 font-bold">{{ system.hardware || '—' }}</span>
          </div>
          <div class="flex justify-between py-0.5 border-b border-white/5">
            <span class="text-gray-400">Kiến trúc:</span>
            <span class="text-sky-300 font-bold">{{ system.arch || '—' }}</span>
          </div>
          <div class="flex justify-between py-0.5 border-b border-white/5">
            <span class="text-gray-400">Kernel:</span>
            <span class="text-purple-300 font-bold">{{ system.kernel || '—' }}</span>
          </div>
          <div class="flex justify-between py-0.5">
            <span class="text-gray-400">Firmware:</span>
            <span class="text-emerald-300 font-bold">{{ system.firmwareVersion || '—' }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- ROW 3: ACTIVE CLIENTS & QUICK ACTIONS -->
    <div class="shrink-0 grid grid-cols-1 lg:grid-cols-3 gap-2">
      <!-- Connected DHCP Clients Table -->
      <div class="surface-panel p-2.5 flex flex-col justify-between lg:col-span-2">
        <div class="flex items-center justify-between pb-1.5 mb-1.5 border-b border-white/10">
          <span class="font-bold text-gray-200 text-xs uppercase tracking-wider flex items-center gap-1.5">
            <span class="w-2 h-2 rounded-full bg-emerald-400"></span>
            Thiết Bị Đang Kết Nối ({{ network.clientCount }})
          </span>
          <RouterLink to="/access" class="text-[11px] text-sky-400 hover:underline font-semibold">DHCP & thuê IP →</RouterLink>
        </div>

        <div class="overflow-auto h-48">
          <table class="w-full text-left text-xs border-collapse">
            <thead>
              <tr class="border-b border-white/10 text-[10.5px] uppercase text-gray-400 font-bold tracking-wider">
                <th class="py-1 px-2">Tên máy</th>
                <th class="py-1 px-2">Địa chỉ IPv4</th>
                <th class="py-1 px-2">Địa chỉ MAC</th>
                <th class="py-1 px-2 text-right">Trạng Thái</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-white/5 text-[11.5px] mono">
              <tr v-if="!network.clients.length">
                <td colspan="4" class="text-center text-gray-500 py-3 font-medium">Chưa có thiết bị nào nhận DHCP</td>
              </tr>
              <tr v-for="c in network.clients" :key="c.mac" class="hover:bg-white/[0.03]">
                <td class="py-1 px-2 font-semibold text-gray-200">{{ c.hostname || 'Unknown' }}</td>
                <td class="py-1 px-2 font-bold text-sky-300">{{ c.ip }}</td>
                <td class="py-1 px-2 text-gray-400 text-[11px]">{{ c.mac }}</td>
                <td class="py-1 px-2 text-right">
                  <span class="badge text-[10px]" :class="c.leaseActive ? 'badge-green' : 'badge-gray'">
                    {{ c.leaseActive ? 'TRỰC TUYẾN' : 'HẾT HẠN' }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Quick navigation shortcuts -->
      <div class="surface-panel p-2.5 flex flex-col">
        <div class="flex items-center justify-between pb-1.5 mb-1.5 border-b border-white/10">
          <span class="font-bold text-gray-200 text-xs uppercase tracking-wider flex items-center gap-1.5">
            <span class="w-2 h-2 rounded-full bg-violet-400"></span>
            Truy cập nhanh
          </span>
          <span class="text-[10px] font-bold uppercase tracking-wider text-gray-500">Lối tắt</span>
        </div>
        <div class="dashboard-quick-grid">
          <RouterLink
            v-for="quick in quickActions"
            :key="quick.to"
            :to="quick.to"
            class="dashboard-quick-link"
          >
            <span class="text-base leading-none shrink-0" aria-hidden="true">{{ quick.icon }}</span>
            <span class="min-w-0 truncate">{{ quick.label }}</span>
          </RouterLink>
        </div>
      </div>
    </div>

    <!-- ROW 4: LIVE KERNEL & DAEMON LOG (grows to fill the remaining viewport) -->
    <div class="surface-panel dashboard-grow p-2.5 flex flex-col min-h-0">
        <div class="flex items-center justify-between pb-1.5 mb-1.5 border-b border-white/10">
          <div class="flex items-center gap-2 min-w-0">
            <span class="font-bold text-gray-200 text-xs uppercase tracking-wider flex items-center gap-1.5">
              <span class="w-2 h-2 rounded-full bg-sky-400"></span> Nhật ký hệ thống trực tiếp (logread) </span>
          </div>
          <div class="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              class="px-2 py-0.5 text-[10.5px] rounded bg-red-950/60 hover:bg-red-900/80 text-red-300 border border-red-500/30 transition font-bold cursor-pointer"
              :disabled="clearingLogs"
              @click="clearLogs"
            >
              {{ clearingLogs ? '…' : '🗑 Xóa Log' }}
            </button>
            <RouterLink to="/system" class="text-[11px] text-sky-400 hover:underline font-semibold shrink-0">Xem Tất Cả →</RouterLink>
          </div>
        </div>

        <div class="bg-black/60 rounded border border-white/5 p-2 font-mono text-[11px] text-gray-300 overflow-y-auto flex-1 min-h-[8rem] space-y-0.5">
          <div v-if="!recentLogs.length" class="text-gray-500 py-3 text-center">Bộ đệm log trống sạch sẽ.</div>
          <div v-for="(line, idx) in recentLogs" :key="idx" class="leading-snug hover:bg-white/[0.04] px-1 rounded truncate">
            <span class="text-sky-400 select-none font-bold">›</span> {{ line }}
          </div>
        </div>
    </div>
  </div>

  <div
    v-else-if="prefs.state.uiInterface === 'glass'"
    class="view-shell dashboard-glass h-full overflow-y-auto xl:overflow-hidden p-3 sm:p-4 flex flex-col gap-3"
  >
    <div
      v-if="actionNotice"
      class="r3p-toast"
      :class="actionNotice.includes('Lỗi') || actionNotice.includes('Thất bại') ? 'r3p-toast-error' : 'r3p-toast-success'"
      role="status"
      aria-live="polite"
    >
      <span class="r3p-toast-text">{{ actionNotice }}</span>
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="actionNotice = null">✕</button>
    </div>

    <div v-if="dashboardError" class="glass-alert shrink-0" role="alert">
      <span class="min-w-0 break-words">{{ dashboardError }}</span>
      <button type="button" class="glass-pill-btn" @click="refreshDashboard(false)">Thử lại</button>
    </div>

    <!-- GREETING / KPIs -->
    <div class="shrink-0 grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-3">
      <section class="glass-card glass-greeting">
        <div class="flex items-center justify-between gap-3">
          <p class="glass-eyebrow">{{ glassDateLabel }}</p>
          <span class="glass-state-pill" :class="{ offline: !system.connected }">
            <span class="w-2 h-2 rounded-full" :class="system.connected ? 'bg-emerald-400' : 'bg-rose-400'"></span>
            {{ system.connected ? 'Trực tuyến' : 'Mất kết nối' }}
          </span>
        </div>
        <h2 class="glass-greeting-title">{{ glassGreeting }}</h2>
        <p class="glass-greeting-host">
          <b>{{ system.hostname || 'R3P-Router' }}</b>
          <span> · {{ system.hardware || 'Xiaomi Mi Router 3 Pro' }}</span>
        </p>
        <div class="glass-greeting-meta">
          <span>Hoạt động {{ Math.floor((system.uptime || 0) / 86400) }}d {{ Math.floor(((system.uptime || 0) % 86400) / 3600) }}h</span>
          <span>Tải {{ system.loadAvg[0] !== undefined ? system.loadAvg[0].toFixed(2) : '0.00' }}</span>
        </div>
        <div class="glass-greeting-actions">
          <button type="button" class="glass-pill-btn" :disabled="loading" @click="refreshDashboard(false)">
            {{ loading ? 'Đang đồng bộ…' : 'Đồng bộ' }}
          </button>
          <button type="button" class="glass-pill-btn glass-pill-btn-subtle" @click="flushCache">Giải phóng cache</button>
        </div>
      </section>

      <section class="glass-card glass-kpi">
        <div class="glass-kpi-top">
          <span class="glass-kpi-label">Tải CPU</span>
          <span class="glass-soft-pill">{{ cpuTempItem.temp_celsius > 0 ? `${cpuTempItem.temp_celsius.toFixed(0)}°C` : '—' }}</span>
        </div>
        <div class="glass-kpi-number">{{ (system.cpu || 0).toFixed(1) }}<small>%</small></div>
        <div class="glass-spark">
          <svg viewBox="0 0 300 62" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ tải CPU ${(system.cpu || 0).toFixed(1)}%`">
            <defs>
              <linearGradient id="glassCpuGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#3b82f6" stop-opacity="0.32" />
                <stop offset="100%" stop-color="#3b82f6" stop-opacity="0.02" />
              </linearGradient>
            </defs>
            <line x1="0" y1="16" x2="300" y2="16" class="spark-grid" />
            <line x1="0" y1="32" x2="300" y2="32" class="spark-grid" />
            <line x1="0" y1="48" x2="300" y2="48" class="spark-grid" />
            <path :d="generateAreaPath(cpuHistory, 100, 300, 62)" fill="url(#glassCpuGrad)" />
            <polyline :points="generatePoints(cpuHistory, 100, 300, 62)" fill="none" stroke="#3b82f6" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </div>
        <div class="glass-kpi-foot">
          <span>Load {{ system.loadAvg[0] !== undefined ? system.loadAvg[0].toFixed(2) : '0.00' }}</span>
          <span>{{ system.arch || '—' }}</span>
        </div>
      </section>

      <section class="glass-card glass-kpi">
        <div class="glass-kpi-top">
          <span class="glass-kpi-label">Bộ nhớ RAM</span>
          <span class="glass-soft-pill">{{ (system.ramUsed || 0).toFixed(0) }}/{{ system.ramTotal || 512 }} MB</span>
        </div>
        <div class="glass-kpi-number">{{ (system.ram || 0).toFixed(0) }}<small>%</small></div>
        <div class="glass-spark">
          <svg viewBox="0 0 300 62" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ sử dụng RAM ${(system.ram || 0).toFixed(0)}%`">
            <defs>
              <linearGradient id="glassRamGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#8b5cf6" stop-opacity="0.32" />
                <stop offset="100%" stop-color="#8b5cf6" stop-opacity="0.02" />
              </linearGradient>
            </defs>
            <line x1="0" y1="16" x2="300" y2="16" class="spark-grid" />
            <line x1="0" y1="32" x2="300" y2="32" class="spark-grid" />
            <line x1="0" y1="48" x2="300" y2="48" class="spark-grid" />
            <path :d="generateAreaPath(ramHistory, 100, 300, 62)" fill="url(#glassRamGrad)" />
            <polyline :points="generatePoints(ramHistory, 100, 300, 62)" fill="none" stroke="#8b5cf6" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </div>
        <div class="glass-kpi-foot">
          <span>Khả dụng {{ system.ramTotal ? `${Math.max(0, system.ramTotal - (system.ramUsed || 0)).toFixed(0)} MB` : '—' }}</span>
          <span>{{ system.ramPhysical || 512 }}MB DDR3</span>
        </div>
      </section>

      <section class="glass-card glass-kpi">
        <div class="glass-kpi-top">
          <span class="glass-kpi-label">Băng thông WAN</span>
          <span class="glass-soft-pill">{{ system.internet?.wan_iface?.toUpperCase() || 'WAN' }}</span>
        </div>
        <div class="glass-wan-numbers">
          <span class="glass-wan-down">↓ {{ formatRate(totalRxRate) }}</span>
          <span class="glass-wan-up">↑ {{ formatRate(totalTxRate) }}</span>
        </div>
        <div class="glass-spark">
          <svg viewBox="0 0 300 62" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ băng thông WAN: tải xuống ${formatRate(totalRxRate)}, tải lên ${formatRate(totalTxRate)}`">
            <defs>
              <linearGradient id="glassRxGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#14b8a6" stop-opacity="0.3" />
                <stop offset="100%" stop-color="#14b8a6" stop-opacity="0.02" />
              </linearGradient>
            </defs>
            <line x1="0" y1="16" x2="300" y2="16" class="spark-grid" />
            <line x1="0" y1="32" x2="300" y2="32" class="spark-grid" />
            <line x1="0" y1="48" x2="300" y2="48" class="spark-grid" />
            <path :d="generateAreaPath(rxHistory, netChartMax, 300, 62)" fill="url(#glassRxGrad)" />
            <polyline :points="generatePoints(rxHistory, netChartMax, 300, 62)" fill="none" stroke="#14b8a6" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
            <polyline :points="generatePoints(txHistory, netChartMax, 300, 62)" fill="none" stroke="#3b82f6" stroke-width="2" stroke-dasharray="4,4" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </div>
        <div class="glass-kpi-foot">
          <span>RX {{ formatMB(Math.round(network.totalRx / 1024)) }}</span>
          <span>TX {{ formatMB(Math.round(network.totalTx / 1024)) }}</span>
        </div>
      </section>
    </div>

    <!-- CLIENTS / LOGS (TABBED, NO EXTRA SCROLL) + RIGHT STACK -->
    <div class="flex-1 min-h-0 grid grid-cols-1 xl:grid-cols-12 gap-3">
      <section class="glass-card xl:col-span-8 flex flex-col min-h-[250px]">
        <div class="glass-card-head items-center">
          <div class="glass-seg-tabs" role="tablist" aria-label="Thiết bị và nhật ký trực tiếp">
            <button
              type="button"
              role="tab"
              :aria-selected="glassTab === 'clients'"
              class="glass-seg-btn"
              :class="{ active: glassTab === 'clients' }"
              @click="glassTab = 'clients'"
            >
              Thiết bị đang kết nối <span class="glass-count">{{ network.clientCount }}</span>
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="glassTab === 'logs'"
              class="glass-seg-btn"
              :class="{ active: glassTab === 'logs' }"
              @click="glassTab = 'logs'"
            >
              Nhật ký trực tiếp <span class="glass-count">{{ recentLogs.length }}</span>
            </button>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <button
              v-if="glassTab === 'logs'"
              type="button"
              class="glass-mini-btn glass-mini-btn-danger"
              :disabled="clearingLogs"
              @click="clearLogs"
            >
              {{ clearingLogs ? '…' : 'Xóa log' }}
            </button>
            <RouterLink :to="glassTab === 'clients' ? '/access' : '/system'" class="glass-link">
              {{ glassTab === 'clients' ? 'Quản lý DHCP →' : 'Xem tất cả →' }}
            </RouterLink>
          </div>
        </div>

        <div v-if="glassTab === 'clients'" class="glass-table-wrap flex-1 min-h-0">
          <table class="glass-table">
            <thead>
              <tr>
                <th>Tên máy</th>
                <th>Địa chỉ IPv4</th>
                <th>MAC</th>
                <th class="text-right">Trạng thái</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!network.clients.length">
                <td colspan="4" class="text-center glass-muted py-5">Chưa có thiết bị nào nhận DHCP</td>
              </tr>
              <tr v-for="c in network.clients" :key="c.mac">
                <td class="font-semibold" style="color: var(--text-primary)">{{ c.hostname || 'Unknown' }}</td>
                <td class="mono">{{ c.ip }}</td>
                <td class="mono glass-muted">{{ c.mac }}</td>
                <td class="text-right">
                  <span class="glass-status-badge" :class="c.leaseActive ? 'online' : 'expired'">
                    {{ c.leaseActive ? 'Trực tuyến' : 'Hết hạn' }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-else class="glass-log overflow-y-auto flex-1 min-h-0">
          <div v-if="!recentLogs.length" class="glass-muted py-5 text-center">Bộ đệm log trống sạch sẽ.</div>
          <div v-for="(line, idx) in recentLogs" :key="idx" class="glass-log-line">
            <span aria-hidden="true">›</span> {{ line }}
          </div>
        </div>
      </section>

      <div class="xl:col-span-4 flex flex-col gap-3 min-h-0">
        <section class="glass-card glass-storage">
          <div class="glass-card-head">
            <div>
              <h3 class="glass-card-title">Lưu trữ</h3>
            </div>
            <div class="flex items-center gap-2">
              <button type="button" class="glass-mini-btn" :disabled="settingStandby" @click="triggerStandbyNow">Cho nghỉ</button>
              <RouterLink to="/nas" class="glass-link">NAS →</RouterLink>
            </div>
          </div>
          <div class="glass-storage-row">
            <div class="glass-storage-line">
              <span>NAND /overlay</span>
              <b>{{ overlayPercentLabel }}</b>
            </div>
            <div class="glass-bar"><span class="glass-bar-purple" :style="{ width: `${overlayBarWidth}%` }"></span></div>
            <span class="glass-storage-note">{{ overlayCapacityText }}</span>
          </div>
          <div class="glass-storage-row">
            <div class="glass-storage-line">
              <span>USB 3.0 /mnt/sda1</span>
              <b>{{ usbPercentLabel }}</b>
            </div>
            <div class="glass-bar"><span class="glass-bar-teal" :style="{ width: `${usbBarWidth}%` }"></span></div>
            <span class="glass-storage-note">{{ usbCapacityText }}</span>
          </div>
        </section>

        <section class="glass-card glass-quick flex-1 flex flex-col">
          <div class="glass-card-head">
            <div>
              <h3 class="glass-card-title">Truy cập nhanh</h3>
            </div>
          </div>
          <div class="glass-quick-grid flex-1">
            <RouterLink v-for="quick in quickActions" :key="quick.to" :to="quick.to" class="glass-quick-link">
              <span class="glass-quick-icon" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
                  <path stroke-linecap="round" stroke-linejoin="round" :d="quick.iconPath" />
                </svg>
              </span>
              <span class="min-w-0 truncate">{{ quick.label }}</span>
            </RouterLink>
          </div>
        </section>
      </div>
    </div>

    <!-- NETWORK / SERVICES / ADBLOCK -->
    <div class="shrink-0 grid grid-cols-1 lg:grid-cols-3 gap-3">
      <section class="glass-card">
        <div class="glass-card-head">
          <div>
            <p class="glass-eyebrow">Kết nối</p>
            <h3 class="glass-card-title">Cổng mạng &amp; Wi-Fi</h3>
          </div>
          <RouterLink to="/wireless" class="glass-link">Chi tiết →</RouterLink>
        </div>
        <div class="glass-list">
          <div v-for="iface in network.interfaces.filter(i => i.name !== 'lo').slice(0, 3)" :key="iface.name" class="glass-mini-row">
            <div class="flex items-center gap-2 min-w-0">
              <span class="glass-iface-name mono">{{ iface.name }}</span>
              <span class="glass-muted mono truncate">{{ iface.ipv4 || (iface.type === 'lan' ? 'LAN Bridge' : 'Chưa có IP') }}</span>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <span class="glass-muted mono glass-iface-speed hidden sm:inline">↓{{ formatMB(Math.round(iface.rxBytes / 1024)) }} ↑{{ formatMB(Math.round(iface.txBytes / 1024)) }}</span>
              <span class="glass-status-badge" :class="iface.up ? 'online' : 'expired'">{{ iface.up ? 'UP' : 'DOWN' }}</span>
            </div>
          </div>
          <div v-for="r in radios" :key="r.device" class="glass-mini-row">
            <div class="flex items-center gap-2 min-w-0">
              <span class="glass-iface-name mono">{{ r.band }}</span>
              <span class="min-w-0 truncate">SSID {{ r.ssid || 'OpenWrt' }}</span>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <span class="glass-muted mono glass-iface-speed hidden sm:inline">CH {{ r.channel || 'Auto' }} · {{ r.htmode || 'VHT80' }}</span>
              <span class="glass-status-badge" :class="r.enabled ? 'online' : 'expired'">{{ r.enabled ? 'BẬT' : 'TẮT' }}</span>
            </div>
          </div>
        </div>
      </section>

      <section class="glass-card">
        <div class="glass-card-head">
          <div>
            <p class="glass-eyebrow">Procd</p>
            <h3 class="glass-card-title">Dịch vụ hệ thống</h3>
          </div>
          <span class="glass-soft-pill">{{ services.length }} dịch vụ</span>
        </div>
        <div class="glass-service-grid">
          <div v-for="s in services.slice(0, 6)" :key="s.name" class="glass-service">
            <span class="glass-service-dot" :class="{ online: s.running }" aria-hidden="true"></span>
            <div class="min-w-0 flex-1">
              <span class="glass-service-name mono">{{ s.name }}</span>
              <span class="glass-service-pid mono">{{ s.pid ? `PID ${s.pid}` : 'Off' }}</span>
            </div>
            <button v-if="s.name !== 'r3p-api'" type="button" class="glass-service-restart" title="Khởi động lại dịch vụ" @click="quickServiceRestart(s.name)">↻</button>
          </div>
        </div>
      </section>

      <section class="glass-card">
        <div class="glass-card-head">
          <div>
            <p class="glass-eyebrow">Bảo vệ</p>
            <h3 class="glass-card-title">AdBlock &amp; phần cứng</h3>
          </div>
          <RouterLink to="/adblock" class="glass-link">Cài đặt →</RouterLink>
        </div>
        <div class="glass-adblock-row">
          <div class="flex items-center gap-2">
            <span class="glass-service-dot" :class="{ online: adblockEnabled }" aria-hidden="true"></span>
            <span class="font-semibold" style="color: var(--text-primary)">Lá chắn DNS</span>
            <span class="glass-status-badge" :class="adblockEnabled ? 'online' : 'expired'">{{ adblockEnabled ? 'Đang bật' : 'Đã tắt' }}</span>
          </div>
          <span class="glass-adblock-count">{{ adblockRules.toLocaleString() }} quy tắc</span>
        </div>
        <div class="glass-spec-grid">
          <div><span>Bo mạch</span><b>{{ system.hardware || '—' }}</b></div>
          <div><span>Kiến trúc</span><b>{{ system.arch || '—' }}</b></div>
          <div><span>Kernel</span><b>{{ system.kernel || '—' }}</b></div>
          <div><span>Firmware</span><b>{{ system.firmwareVersion || '—' }}</b></div>
        </div>
      </section>
    </div>
  </div>

  <!-- BIG SUR DASHBOARD (Full-Width macOS Control Center + Activity Bento) -->
  <div v-else-if="prefs.state.uiInterface === 'bigsur'" class="view-shell dashboard-bigsur h-full overflow-y-auto xl:overflow-hidden p-3 sm:p-4 flex flex-col gap-3">
    <div
      v-if="actionNotice"
      class="r3p-toast"
      :class="actionNotice.includes('Lỗi') || actionNotice.includes('Thất bại') ? 'r3p-toast-error' : 'r3p-toast-success'"
      role="status"
      aria-live="polite"
    >
      <span class="r3p-toast-text">{{ actionNotice }}</span>
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="actionNotice = null">✕</button>
    </div>

    <div v-if="dashboardError" class="bigsur-alert shrink-0" role="alert">
      <span class="min-w-0 break-words">{{ dashboardError }}</span>
      <button type="button" class="bigsur-btn-outline" @click="refreshDashboard(false)">Thử lại</button>
    </div>

    <!-- ROW 1: macOS Identity Card + 3 Unified Live Activity Sparkline Widgets -->
    <div class="shrink-0 grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-3">
      <!-- 1. macOS Hero Identity Widget -->
      <section class="bigsur-hero-card">
        <div class="bigsur-hero-top">
          <div class="bigsur-hero-brand">
            <span class="bigsur-app-squircle bigsur-tone-blue" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M5 12h14M5 12a2 2 0 01-2-2V6a2 2 0 012-2h14a2 2 0 012 2v4a2 2 0 01-2 2M5 12a2 2 0 00-2 2v4a2 2 0 002 2h14a2 2 0 002-2v-4a2 2 0 00-2-2m-2-4h.01M17 16h.01" />
              </svg>
            </span>
            <div class="bigsur-hero-title truncate">{{ system.hostname || 'R3P-Router' }}</div>
          </div>
          <span class="bigsur-status-chip shrink-0" :class="{ offline: !system.connected }">
            <span class="bigsur-dot-sm" :class="system.connected ? 'online' : 'warn'" aria-hidden="true"></span>
            {{ system.connected ? 'Trực tuyến' : 'Mất kết nối' }}
          </span>
        </div>

        <div class="bigsur-hero-sub truncate">{{ system.hardware || 'Xiaomi Mi Router 3 Pro' }}</div>

        <div class="bigsur-hero-meta mono">
          <span>Hoạt động {{ Math.floor((system.uptime || 0) / 86400) }}d {{ Math.floor(((system.uptime || 0) % 86400) / 3600) }}h</span>
          <span>Linux {{ system.kernel || '—' }}</span>
        </div>

        <div class="bigsur-hero-cta">
          <button type="button" class="bigsur-btn-primary" :disabled="loading" @click="refreshDashboard(false)">
            {{ loading ? 'Đang đồng bộ…' : 'Đồng bộ ↻' }}
          </button>
          <button type="button" class="bigsur-btn-outline" @click="flushCache">Giải phóng cache</button>
        </div>
      </section>

      <!-- 2. CPU Live Sparkline Widget -->
      <article class="bigsur-kpi-card">
        <div class="bigsur-kpi-head">
          <div class="flex items-center gap-2 min-w-0">
            <span class="bigsur-mini-squircle bigsur-tone-sky" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M9 3v2m6-2v2M9 19v2m6-2v2M5 9H3m2 6H3m18-6h-2m2 6h-2M7 19h10a2 2 0 002-2V7a2 2 0 00-2-2H7a2 2 0 00-2 2v10a2 2 0 002 2zM9 9h6v6H9V9z" />
              </svg>
            </span>
            <span class="bigsur-kpi-label">Tải CPU</span>
          </div>
          <span class="bigsur-count mono">{{ cpuTempItem.temp_celsius > 0 ? `${cpuTempItem.temp_celsius.toFixed(0)}°C` : '—' }}</span>
        </div>
        <div class="bigsur-metric-value">{{ (system.cpu || 0).toFixed(1) }}<small>%</small></div>
        <div class="bigsur-spark">
          <svg viewBox="0 0 300 62" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ tải CPU ${(system.cpu || 0).toFixed(1)}%`">
            <defs>
              <linearGradient id="bigsurCpuGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#0284c7" stop-opacity="0.32" />
                <stop offset="100%" stop-color="#0284c7" stop-opacity="0.02" />
              </linearGradient>
            </defs>
            <line x1="0" y1="16" x2="300" y2="16" class="spark-grid" />
            <line x1="0" y1="32" x2="300" y2="32" class="spark-grid" />
            <line x1="0" y1="48" x2="300" y2="48" class="spark-grid" />
            <path :d="generateAreaPath(cpuHistory, 100, 300, 62)" fill="url(#bigsurCpuGrad)" />
            <polyline :points="generatePoints(cpuHistory, 100, 300, 62)" fill="none" stroke="#0284c7" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </div>
        <div class="bigsur-metric-foot mono">
          <span>Load {{ system.loadAvg[0] !== undefined ? system.loadAvg[0].toFixed(2) : '0.00' }}</span>
          <span>{{ system.arch || 'mipsle' }}</span>
        </div>
      </article>

      <!-- 3. RAM Live Sparkline Widget -->
      <article class="bigsur-kpi-card">
        <div class="bigsur-kpi-head">
          <div class="flex items-center gap-2 min-w-0">
            <span class="bigsur-mini-squircle bigsur-tone-violet" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M4 7v10c0 1.1.9 2 2 2h12a2 2 0 002-2V7M4 7a2 2 0 012-2h12a2 2 0 012 2M4 7h16M8 11v4m4-4v4m4-4v4" />
              </svg>
            </span>
            <span class="bigsur-kpi-label">Bộ nhớ RAM</span>
          </div>
          <span class="bigsur-count mono">{{ (system.ramUsed || 0).toFixed(0) }}/{{ system.ramTotal || 512 }} MB</span>
        </div>
        <div class="bigsur-metric-value">{{ (system.ram || 0).toFixed(0) }}<small>%</small></div>
        <div class="bigsur-spark">
          <svg viewBox="0 0 300 62" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ sử dụng RAM ${(system.ram || 0).toFixed(0)}%`">
            <defs>
              <linearGradient id="bigsurRamGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#7c3aed" stop-opacity="0.32" />
                <stop offset="100%" stop-color="#7c3aed" stop-opacity="0.02" />
              </linearGradient>
            </defs>
            <line x1="0" y1="16" x2="300" y2="16" class="spark-grid" />
            <line x1="0" y1="32" x2="300" y2="32" class="spark-grid" />
            <line x1="0" y1="48" x2="300" y2="48" class="spark-grid" />
            <path :d="generateAreaPath(ramHistory, 100, 300, 62)" fill="url(#bigsurRamGrad)" />
            <polyline :points="generatePoints(ramHistory, 100, 300, 62)" fill="none" stroke="#7c3aed" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </div>
        <div class="bigsur-metric-foot mono">
          <span>Khả dụng {{ system.ramTotal ? `${Math.max(0, system.ramTotal - (system.ramUsed || 0)).toFixed(0)} MB` : '—' }}</span>
          <span>{{ system.ramPhysical || 512 }}MB DDR3</span>
        </div>
      </article>

      <!-- 4. WAN Bandwidth Live Sparkline Widget -->
      <article class="bigsur-kpi-card">
        <div class="bigsur-kpi-head">
          <div class="flex items-center gap-2 min-w-0">
            <span class="bigsur-mini-squircle bigsur-tone-teal" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M7 16V4m0 0L3 8m4-4l4 4m6 0v12m0 0l4-4m-4 4l-4-4" />
              </svg>
            </span>
            <span class="bigsur-kpi-label">Băng thông WAN</span>
          </div>
          <span class="bigsur-count mono">{{ system.internet?.wan_iface?.toUpperCase() || 'WAN' }}</span>
        </div>
        <div class="bigsur-wan-rates mono">
          <span class="down">↓ {{ formatRate(totalRxRate) }}</span>
          <span class="up">↑ {{ formatRate(totalTxRate) }}</span>
        </div>
        <div class="bigsur-spark">
          <svg viewBox="0 0 300 62" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ băng thông WAN: tải xuống ${formatRate(totalRxRate)}, tải lên ${formatRate(totalTxRate)}`">
            <defs>
              <linearGradient id="bigsurRxGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#0d9488" stop-opacity="0.3" />
                <stop offset="100%" stop-color="#0d9488" stop-opacity="0.02" />
              </linearGradient>
            </defs>
            <line x1="0" y1="16" x2="300" y2="16" class="spark-grid" />
            <line x1="0" y1="32" x2="300" y2="32" class="spark-grid" />
            <line x1="0" y1="48" x2="300" y2="48" class="spark-grid" />
            <path :d="generateAreaPath(rxHistory, netChartMax, 300, 62)" fill="url(#bigsurRxGrad)" />
            <polyline :points="generatePoints(rxHistory, netChartMax, 300, 62)" fill="none" stroke="#0d9488" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
            <polyline :points="generatePoints(txHistory, netChartMax, 300, 62)" fill="none" stroke="#1473e6" stroke-width="2" stroke-dasharray="4,4" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </div>
        <div class="bigsur-metric-foot mono">
          <span>RX {{ formatMB(Math.round(network.totalRx / 1024)) }}</span>
          <span>TX {{ formatMB(Math.round(network.totalTx / 1024)) }}</span>
        </div>
      </article>
    </div>

    <!-- ROW 2: Control Center Bento Workspace (Clients/Services/Logs + Storage + Network/Wi-Fi) -->
    <div class="flex-1 min-h-0 grid grid-cols-1 xl:grid-cols-12 gap-3">
      <!-- Left 7 cols: Tabbed macOS Sheet -->
      <section class="bigsur-panel xl:col-span-7 flex flex-col min-h-[260px]">
        <div class="bigsur-panel-head">
          <div class="bigsur-pill-tabs" role="tablist" aria-label="Bảng dữ liệu hoạt động">
            <button
              type="button"
              role="tab"
              :aria-selected="bigsurTab === 'clients'"
              class="bigsur-pill-tab"
              :class="{ active: bigsurTab === 'clients' }"
              @click="bigsurTab = 'clients'"
            >
              Thiết bị DHCP ({{ network.clientCount }})
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="bigsurTab === 'services'"
              class="bigsur-pill-tab"
              :class="{ active: bigsurTab === 'services' }"
              @click="bigsurTab = 'services'"
            >
              Dịch vụ Procd ({{ services.length }})
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="bigsurTab === 'logs'"
              class="bigsur-pill-tab"
              :class="{ active: bigsurTab === 'logs' }"
              @click="bigsurTab = 'logs'"
            >
              Nhật ký ({{ recentLogs.length }})
            </button>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <button
              v-if="bigsurTab === 'logs'"
              type="button"
              class="bigsur-btn-outline bigsur-btn-xs"
              :disabled="clearingLogs"
              @click="clearLogs"
            >
              {{ clearingLogs ? '…' : 'Xóa log' }}
            </button>
            <RouterLink :to="bigsurTab === 'clients' ? '/access' : '/system'" class="bigsur-link">
              {{ bigsurTab === 'clients' ? 'Quản lý DHCP →' : 'Chi tiết →' }}
            </RouterLink>
          </div>
        </div>

        <div v-if="bigsurTab === 'clients'" class="bigsur-table-wrap flex-1 min-h-0">
          <table class="bigsur-table">
            <thead>
              <tr>
                <th>Thiết bị</th>
                <th>Địa chỉ IPv4</th>
                <th>MAC</th>
                <th class="text-right">Trạng thái</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!network.clients.length">
                <td colspan="4" class="text-center py-6 bigsur-muted">Chưa ghi nhận thiết bị DHCP.</td>
              </tr>
              <tr v-for="client in network.clients" :key="client.mac">
                <td class="font-semibold">{{ client.hostname || 'Unknown' }}</td>
                <td class="mono">{{ client.ip }}</td>
                <td class="mono bigsur-muted">{{ client.mac }}</td>
                <td class="text-right">
                  <span class="bigsur-badge" :class="client.leaseActive ? 'ok' : 'off'">
                    {{ client.leaseActive ? 'Trực tuyến' : 'Hết hạn' }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-else-if="bigsurTab === 'services'" class="flex-1 min-h-0 overflow-y-auto pr-1">
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <div v-for="s in services" :key="s.name" class="bigsur-subrow">
              <div class="flex items-center gap-2.5 min-w-0">
                <span class="bigsur-dot-sm" :class="s.running ? 'online' : 'warn'" aria-hidden="true"></span>
                <div class="min-w-0">
                  <div class="mono font-semibold text-[13px] truncate">{{ s.name }}</div>
                  <div class="mono text-[11px] bigsur-muted">{{ s.pid ? `PID ${s.pid}` : 'Đã dừng' }}</div>
                </div>
              </div>
              <button
                v-if="s.name !== 'r3p-api'"
                type="button"
                class="bigsur-btn-outline bigsur-btn-xs"
                title="Khởi động lại dịch vụ"
                @click="quickServiceRestart(s.name)"
              >
                ↻
              </button>
            </div>
          </div>
        </div>

        <div v-else class="bigsur-log-box flex-1 min-h-0">
          <div v-if="!recentLogs.length" class="bigsur-muted py-6 text-center">Bộ đệm log trống sạch sẽ.</div>
          <div v-for="(line, idx) in recentLogs" :key="idx" class="bigsur-log-line">
            <span aria-hidden="true">›</span> {{ line }}
          </div>
        </div>
      </section>

      <!-- Right 5 cols: Storage & Network/Wi-Fi Control Center Modules -->
      <div class="xl:col-span-5 flex flex-col gap-3 min-h-0">
        <!-- Storage Card -->
        <section class="bigsur-panel flex flex-col gap-2.5">
          <div class="bigsur-panel-head mb-0">
            <div class="flex items-center gap-2">
              <span class="bigsur-mini-squircle bigsur-tone-emerald" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M5 8h14M5 8a2 2 0 110-4h14a2 2 0 110 4M5 8v10a2 2 0 002 2h10a2 2 0 002-2V8m-9 4h4" />
                </svg>
              </span>
              <h3>Lưu trữ &amp; USB 3.0</h3>
            </div>
            <div class="flex items-center gap-2">
              <button type="button" class="bigsur-btn-outline bigsur-btn-xs" :disabled="settingStandby" @click="triggerStandbyNow">
                {{ settingStandby ? '…' : 'Cho nghỉ' }}
              </button>
              <RouterLink to="/nas" class="bigsur-link">NAS →</RouterLink>
            </div>
          </div>

          <div class="bigsur-storage-item">
            <div class="flex items-center justify-between text-[13px] font-semibold">
              <span>NAND (/overlay)</span>
              <span class="mono">{{ overlayPercentLabel }}</span>
            </div>
            <div class="bigsur-bar"><span class="purple" :style="{ width: `${overlayBarWidth}%` }"></span></div>
            <span class="bigsur-storage-sub mono">{{ overlayCapacityText }}</span>
          </div>

          <div class="bigsur-storage-item">
            <div class="flex items-center justify-between text-[13px] font-semibold">
              <span class="flex items-center gap-2">
                USB 3.0 (/mnt/sda1)
                <span class="bigsur-badge ok">{{ diskTempItem?.disk_state === 'standby' ? 'Sleep' : (diskTempItem?.temp_celsius ? `${diskTempItem.temp_celsius.toFixed(0)}°C` : 'ext4') }}</span>
              </span>
              <span class="mono">{{ usbPercentLabel }}</span>
            </div>
            <div class="bigsur-bar"><span class="teal" :style="{ width: `${usbBarWidth}%` }"></span></div>
            <span class="bigsur-storage-sub mono">{{ usbCapacityText }}</span>
          </div>
        </section>

        <!-- Ports & Wi-Fi Card -->
        <section class="bigsur-panel flex-1 flex flex-col gap-2 min-h-0">
          <div class="bigsur-panel-head mb-0">
            <div class="flex items-center gap-2">
              <span class="bigsur-mini-squircle bigsur-tone-indigo" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M8.111 16.404a5.5 5.5 0 017.778 0M12 20h.01m-7.08-7.071c3.904-3.905 10.236-3.905 14.141 0M1.394 9.393c5.857-5.857 15.355-5.857 21.213 0" />
                </svg>
              </span>
              <h3>Cổng mạng &amp; Wi-Fi MT7615N</h3>
            </div>
            <RouterLink to="/wireless" class="bigsur-link">Wi-Fi →</RouterLink>
          </div>

          <div class="bigsur-list flex-1 overflow-y-auto">
            <div v-for="iface in network.interfaces.filter(i => i.name !== 'lo').slice(0, 3)" :key="iface.name" class="bigsur-subrow bigsur-subrow-compact">
              <div class="flex items-center gap-2 min-w-0">
                <span class="mono font-bold text-[12.5px] min-w-[46px]">{{ iface.name }}</span>
                <span class="mono text-[12px] bigsur-muted truncate">{{ iface.ipv4 || (iface.type === 'lan' ? 'LAN Bridge' : 'Chưa có IP') }}</span>
              </div>
              <span class="bigsur-badge" :class="iface.up ? 'ok' : 'off'">{{ iface.up ? 'UP' : 'DOWN' }}</span>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-1.5">
              <div v-for="r in radios" :key="r.device" class="bigsur-subrow bigsur-subrow-compact">
                <div class="min-w-0">
                  <div class="mono font-bold text-[12px] leading-tight">{{ r.band }} · CH {{ r.channel || 'Auto' }}</div>
                  <div class="text-[11.5px] bigsur-muted truncate">{{ r.ssid || 'OpenWrt' }}</div>
                </div>
                <span class="bigsur-badge shrink-0" :class="r.enabled ? 'ok' : 'off'">{{ r.enabled ? 'BẬT' : 'TẮT' }}</span>
              </div>
            </div>
          </div>
        </section>
      </div>
    </div>

    <!-- ROW 3: AdBlock & Hardware + 6 macOS Colorful Quick App Tiles -->
    <div class="shrink-0 grid grid-cols-1 lg:grid-cols-12 gap-3">
      <section class="bigsur-panel lg:col-span-6 flex flex-col gap-2.5">
        <div class="bigsur-panel-head mb-0">
          <div class="flex items-center gap-2">
            <span class="bigsur-mini-squircle bigsur-tone-rose" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z" />
              </svg>
            </span>
            <h3>AdBlock DNS &amp; Phần cứng</h3>
          </div>
          <div class="flex items-center gap-2">
            <span class="bigsur-badge" :class="adblockEnabled ? 'ok' : 'off'">
              {{ adblockEnabled ? `Đang bật · ${adblockRules.toLocaleString()} quy tắc` : 'Đã tắt' }}
            </span>
            <RouterLink to="/adblock" class="bigsur-link">Cài đặt →</RouterLink>
          </div>
        </div>
        <div class="bigsur-spec-row">
          <div><span>Bo mạch</span><b>{{ system.hardware || '—' }}</b></div>
          <div><span>Kiến trúc</span><b>{{ system.arch || '—' }}</b></div>
          <div><span>Kernel</span><b>{{ system.kernel || '—' }}</b></div>
          <div><span>Firmware</span><b>{{ system.firmwareVersion || '—' }}</b></div>
        </div>
      </section>

      <section class="bigsur-panel lg:col-span-6 flex flex-col gap-2.5">
        <div class="bigsur-panel-head mb-0">
          <div class="flex items-center gap-2">
            <span class="bigsur-mini-squircle bigsur-tone-amber" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M4 5a1 1 0 011-1h4a1 1 0 011 1v4a1 1 0 01-1 1H5a1 1 0 01-1-1V5zm10 0a1 1 0 011-1h4a1 1 0 011 1v4a1 1 0 01-1 1h-4a1 1 0 01-1-1V5zM4 15a1 1 0 011-1h4a1 1 0 011 1v4a1 1 0 01-1 1H5a1 1 0 01-1-1v-4zm10 0a1 1 0 011-1h4a1 1 0 011 1v4a1 1 0 01-1 1h-4a1 1 0 01-1-1v-4z" />
              </svg>
            </span>
            <h3>Truy cập nhanh</h3>
          </div>
          <span class="bigsur-muted text-xs font-semibold">6 ứng dụng</span>
        </div>
        <div class="bigsur-quick-grid">
          <RouterLink v-for="quick in quickActions" :key="quick.to" :to="quick.to" class="bigsur-quick-tile">
            <span class="bigsur-mini-squircle" :class="`bigsur-tone-${quick.tone}`" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" :d="quick.iconPath" />
              </svg>
            </span>
            <span class="min-w-0 truncate">{{ quick.label }}</span>
          </RouterLink>
        </div>
      </section>
    </div>
  </div>

  <!-- LIQUID GLASS (iOS 26 / TAHOE) DASHBOARD — Full-Function Optical Bento -->
  <div
    v-else-if="prefs.state.uiInterface === 'liquid'"
    class="view-shell dashboard-liquid h-full overflow-y-auto xl:overflow-hidden p-3 sm:p-4 flex flex-col gap-3"
  >
    <div
      v-if="actionNotice"
      class="r3p-toast"
      :class="actionNotice.includes('Lỗi') || actionNotice.includes('Thất bại') ? 'r3p-toast-error' : 'r3p-toast-success'"
      role="status"
      aria-live="polite"
    >
      <span class="r3p-toast-text">{{ actionNotice }}</span>
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="actionNotice = null">✕</button>
    </div>

    <div v-if="dashboardError" class="liquid-alert shrink-0" role="alert">
      <span class="min-w-0 break-words">{{ dashboardError }}</span>
      <button type="button" class="liquid-pill liquid-pill-subtle" @click="refreshDashboard(false)">Thử lại</button>
    </div>

    <!-- ROW 1: Hero Status Card + 3 Unified Optical Sparkline KPI Capsules -->
    <div class="shrink-0 grid grid-cols-1 md:grid-cols-2 xl:grid-cols-12 gap-3">
      <!-- Hero Status Card -->
      <section class="liquid-card liquid-iridescent-rim xl:col-span-3 flex flex-col justify-between gap-2">
        <div class="flex items-center justify-between gap-2">
          <p class="liquid-eyebrow truncate">{{ glassDateLabel }}</p>
          <span class="liquid-badge shrink-0" :class="system.connected ? 'ok' : 'off'">
            <span class="w-1.5 h-1.5 rounded-full" :class="system.connected ? 'bg-emerald-400' : 'bg-rose-400'" aria-hidden="true"></span>
            {{ system.connected ? 'Trực tuyến' : 'Mất kết nối' }}
          </span>
        </div>

        <div class="flex items-center gap-2.5 min-w-0">
          <div class="liquid-status-orb" :class="system.connected ? 'online' : 'offline'" aria-hidden="true">
            <span class="liquid-status-orb-core"></span>
          </div>
          <h2 class="liquid-hero-title truncate">{{ glassGreeting }}</h2>
        </div>

        <div class="liquid-hero-meta">
          <div class="liquid-hero-host truncate">
            <b>{{ system.hostname || 'R3P-Router' }}</b>
            <span> · {{ system.hardware || 'Xiaomi Mi Router 3 Pro' }}</span>
          </div>
          <div class="liquid-hero-stats mono">
            <span>Uptime {{ Math.floor((system.uptime || 0) / 86400) }}d {{ Math.floor(((system.uptime || 0) % 86400) / 3600) }}h</span>
            <span>Load {{ system.loadAvg[0] !== undefined ? system.loadAvg[0].toFixed(2) : '0.00' }}</span>
          </div>
        </div>

        <div class="flex items-center gap-1.5">
          <button type="button" class="liquid-pill liquid-pill-primary liquid-hero-btn" :disabled="loading" @click="refreshDashboard(false)">
            {{ loading ? 'Đang đồng bộ…' : 'Đồng bộ ↻' }}
          </button>
          <button type="button" class="liquid-pill liquid-pill-subtle liquid-hero-btn" @click="flushCache">
            Giải phóng Cache
          </button>
        </div>
      </section>

      <!-- 3 Unified Optical Sparkline KPI Cards -->
      <div class="md:col-span-1 xl:col-span-9 grid grid-cols-1 sm:grid-cols-3 gap-3">
        <!-- 1. CPU -->
        <section class="liquid-card liquid-kpi flex flex-col justify-between gap-2">
          <div class="flex items-center justify-between gap-2">
            <span class="liquid-kpi-label">Tải CPU</span>
            <span class="liquid-chip mono">{{ cpuTempItem.temp_celsius > 0 ? `${cpuTempItem.temp_celsius.toFixed(0)}°C` : '—' }}</span>
          </div>
          <div class="liquid-kpi-value">
            {{ (system.cpu || 0).toFixed(1) }}<small>%</small>
          </div>
          <div class="liquid-spark">
            <svg viewBox="0 0 300 58" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ tải CPU ${(system.cpu || 0).toFixed(1)}%`">
              <defs>
                <linearGradient id="liquidCpuGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stop-color="#38bdf8" stop-opacity="0.38" />
                  <stop offset="100%" stop-color="#38bdf8" stop-opacity="0.02" />
                </linearGradient>
              </defs>
              <line x1="0" y1="15" x2="300" y2="15" class="spark-grid" />
              <line x1="0" y1="30" x2="300" y2="30" class="spark-grid" />
              <line x1="0" y1="45" x2="300" y2="45" class="spark-grid" />
              <path :d="generateAreaPath(cpuHistory, 100, 300, 58)" fill="url(#liquidCpuGrad)" />
              <polyline :points="generatePoints(cpuHistory, 100, 300, 58)" fill="none" stroke="#38bdf8" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </div>
          <div class="liquid-kpi-foot mono">
            <span>{{ system.arch || 'mipsle' }}</span>
            <span>Load {{ system.loadAvg[0] !== undefined ? system.loadAvg[0].toFixed(2) : '0.00' }}</span>
          </div>
        </section>

        <!-- 2. RAM -->
        <section class="liquid-card liquid-kpi flex flex-col justify-between gap-2">
          <div class="flex items-center justify-between gap-2">
            <span class="liquid-kpi-label">Bộ nhớ RAM</span>
            <span class="liquid-chip mono">{{ (system.ramUsed || 0).toFixed(0) }}/{{ system.ramTotal || 512 }} MB</span>
          </div>
          <div class="liquid-kpi-value">
            {{ (system.ram || 0).toFixed(0) }}<small>%</small>
          </div>
          <div class="liquid-spark">
            <svg viewBox="0 0 300 58" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ sử dụng RAM ${(system.ram || 0).toFixed(0)}%`">
              <defs>
                <linearGradient id="liquidRamGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stop-color="#a78bfa" stop-opacity="0.38" />
                  <stop offset="100%" stop-color="#a78bfa" stop-opacity="0.02" />
                </linearGradient>
              </defs>
              <line x1="0" y1="15" x2="300" y2="15" class="spark-grid" />
              <line x1="0" y1="30" x2="300" y2="30" class="spark-grid" />
              <line x1="0" y1="45" x2="300" y2="45" class="spark-grid" />
              <path :d="generateAreaPath(ramHistory, 100, 300, 58)" fill="url(#liquidRamGrad)" />
              <polyline :points="generatePoints(ramHistory, 100, 300, 58)" fill="none" stroke="#a78bfa" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </div>
          <div class="liquid-kpi-foot mono">
            <span>Khả dụng {{ system.ramTotal ? `${Math.max(0, system.ramTotal - (system.ramUsed || 0)).toFixed(0)} MB` : '—' }}</span>
            <span>{{ system.ramPhysical || 512 }}MB DDR3</span>
          </div>
        </section>

        <!-- 3. WAN / Bandwidth -->
        <section class="liquid-card liquid-kpi flex flex-col justify-between gap-2">
          <div class="flex items-center justify-between gap-2">
            <span class="liquid-kpi-label">Băng thông WAN</span>
            <span class="liquid-chip mono">{{ system.internet?.wan_iface?.toUpperCase() || 'WAN' }}</span>
          </div>
          <div class="liquid-wan-numbers mono">
            <span class="down">↓ {{ formatRate(totalRxRate) }}</span>
            <span class="up">↑ {{ formatRate(totalTxRate) }}</span>
          </div>
          <div class="liquid-spark">
            <svg viewBox="0 0 300 58" preserveAspectRatio="none" role="img" :aria-label="`Biểu đồ băng thông WAN: tải xuống ${formatRate(totalRxRate)}, tải lên ${formatRate(totalTxRate)}`">
              <defs>
                <linearGradient id="liquidRxGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stop-color="#2dd4bf" stop-opacity="0.36" />
                  <stop offset="100%" stop-color="#2dd4bf" stop-opacity="0.02" />
                </linearGradient>
              </defs>
              <line x1="0" y1="15" x2="300" y2="15" class="spark-grid" />
              <line x1="0" y1="30" x2="300" y2="30" class="spark-grid" />
              <line x1="0" y1="45" x2="300" y2="45" class="spark-grid" />
              <path :d="generateAreaPath(rxHistory, netChartMax, 300, 58)" fill="url(#liquidRxGrad)" />
              <polyline :points="generatePoints(rxHistory, netChartMax, 300, 58)" fill="none" stroke="#2dd4bf" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
              <polyline :points="generatePoints(txHistory, netChartMax, 300, 58)" fill="none" stroke="#38bdf8" stroke-width="2" stroke-dasharray="4,4" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </div>
          <div class="liquid-kpi-foot mono">
            <span>RX {{ formatMB(Math.round(network.totalRx / 1024)) }}</span>
            <span>TX {{ formatMB(Math.round(network.totalTx / 1024)) }}</span>
          </div>
        </section>
      </div>
    </div>

    <!-- ROW 2: Balanced Bento Middle (Clients/Logs + Dual Storage & Snug 6 Quick Shortcuts) -->
    <div class="flex-1 min-h-0 grid grid-cols-1 xl:grid-cols-12 gap-3">
      <!-- Left (xl:col-span-7): Segmented Clients & Live Logs -->
      <section class="liquid-card xl:col-span-7 flex flex-col min-h-[240px]">
        <div class="flex flex-wrap items-center justify-between gap-2 pb-2.5 mb-2.5 border-b border-[var(--liquid-divider)]">
          <div class="liquid-segmented" role="tablist" aria-label="Dữ liệu trực tiếp">
            <button
              type="button"
              role="tab"
              :aria-selected="liquidTab === 'clients'"
              class="liquid-seg-btn"
              :class="{ active: liquidTab === 'clients' }"
              @click="liquidTab = 'clients'"
            >
              Thiết bị DHCP ({{ network.clientCount }})
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="liquidTab === 'logs'"
              class="liquid-seg-btn"
              :class="{ active: liquidTab === 'logs' }"
              @click="liquidTab = 'logs'"
            >
              Nhật ký trực tiếp ({{ recentLogs.length }})
            </button>
          </div>

          <div class="flex items-center gap-2 shrink-0">
            <button
              v-if="liquidTab === 'logs'"
              type="button"
              class="liquid-pill liquid-pill-subtle liquid-pill-xs"
              :disabled="clearingLogs"
              @click="clearLogs"
            >
              {{ clearingLogs ? '…' : 'Xóa log' }}
            </button>
            <RouterLink
              :to="liquidTab === 'clients' ? '/access' : '/system'"
              class="liquid-link text-[12.5px] font-semibold"
            >
              {{ liquidTab === 'clients' ? 'Quản lý DHCP →' : 'Xem tất cả →' }}
            </RouterLink>
          </div>
        </div>

        <div v-if="liquidTab === 'clients'" class="flex-1 min-h-0 overflow-y-auto pr-1">
          <table class="liquid-table">
            <thead>
              <tr>
                <th>Thiết bị</th>
                <th>IPv4</th>
                <th class="hidden sm:table-cell">MAC</th>
                <th class="text-right">Trạng thái</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!network.clients.length">
                <td colspan="4" class="text-center py-6 opacity-60">Chưa có thiết bị nào nhận DHCP.</td>
              </tr>
              <tr v-for="client in network.clients" :key="client.mac">
                <td class="font-semibold">{{ client.hostname || 'Unknown' }}</td>
                <td class="mono">{{ client.ip }}</td>
                <td class="mono opacity-80 hidden sm:table-cell">{{ client.mac }}</td>
                <td class="text-right">
                  <span class="liquid-badge" :class="client.leaseActive ? 'ok' : 'off'">
                    {{ client.leaseActive ? 'ONLINE' : 'OFFLINE' }}
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-else class="liquid-log-box flex-1 min-h-0 overflow-y-auto">
          <div v-if="!recentLogs.length" class="text-center py-6 opacity-60">Bộ đệm log trống sạch sẽ.</div>
          <div v-for="(line, idx) in recentLogs" :key="idx" class="liquid-log-line">
            <span aria-hidden="true">›</span> {{ line }}
          </div>
        </div>
      </section>

      <!-- Right (xl:col-span-5): Dual Storage (NAND + USB 3.0) + Snug 6 Quick Action Capsules -->
      <div class="xl:col-span-5 flex flex-col gap-3 min-h-0">
        <!-- Storage & USB 3.0 Card (Accurate NAND + USB 3.0 — NEVER /rom) -->
        <section class="liquid-card flex flex-col gap-2.5">
          <div class="flex items-center justify-between gap-2">
            <h3 class="liquid-section-title">Lưu trữ &amp; USB 3.0</h3>
            <div class="flex items-center gap-2 shrink-0">
              <button
                type="button"
                class="liquid-pill liquid-pill-subtle liquid-pill-xs"
                :disabled="settingStandby"
                @click="triggerStandbyNow"
              >
                {{ settingStandby ? '…' : 'Cho SSD Nghỉ' }}
              </button>
              <RouterLink to="/nas" class="liquid-link text-[12.5px] font-semibold">NAS →</RouterLink>
            </div>
          </div>

          <div class="liquid-storage-row">
            <div class="flex items-center justify-between gap-2 text-[13px]">
              <span class="font-semibold">NAND /overlay</span>
              <span class="mono font-bold">{{ overlayPercentLabel }}</span>
            </div>
            <div class="liquid-progress-capsule" role="progressbar" :aria-valuenow="overlayPercent" aria-valuemin="0" aria-valuemax="100" aria-label="Dung lượng NAND /overlay">
              <span class="liquid-progress-fill violet" :style="{ width: `${overlayBarWidth}%` }"></span>
            </div>
            <span class="liquid-storage-note mono">{{ overlayCapacityText }}</span>
          </div>

          <div class="liquid-storage-row">
            <div class="flex items-center justify-between gap-2 text-[13px]">
              <span class="font-semibold flex items-center gap-2">
                USB 3.0 /mnt/sda1
                <span class="liquid-chip mono">{{ diskTempItem?.disk_state === 'standby' ? 'Sleep' : (diskTempItem?.temp_celsius ? `${diskTempItem.temp_celsius.toFixed(0)}°C` : 'ext4') }}</span>
              </span>
              <span class="mono font-bold">{{ usbPercentLabel }}</span>
            </div>
            <div class="liquid-progress-capsule" role="progressbar" :aria-valuenow="usbHddPercent" aria-valuemin="0" aria-valuemax="100" aria-label="Dung lượng USB 3.0 /mnt/sda1">
              <span class="liquid-progress-fill teal" :style="{ width: `${usbBarWidth}%` }"></span>
            </div>
            <span class="liquid-storage-note mono">{{ usbCapacityText }}</span>
          </div>
        </section>

        <!-- 6 Quick Action Capsules (snug, balanced — ZERO dead void!) -->
        <section class="liquid-card flex-1 flex flex-col gap-2.5">
          <div class="flex items-center justify-between">
            <h3 class="liquid-section-title">Truy cập nhanh</h3>
            <span class="text-[11px] uppercase tracking-wider opacity-65 font-semibold">6 lối tắt</span>
          </div>
          <div class="grid grid-cols-2 sm:grid-cols-3 gap-2.5 flex-1 content-stretch">
            <RouterLink
              v-for="quick in quickActions"
              :key="quick.to"
              :to="quick.to"
              class="liquid-quick-pill"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" aria-hidden="true">
                <path stroke-linecap="round" stroke-linejoin="round" :d="quick.iconPath" />
              </svg>
              <span class="min-w-0 truncate">{{ quick.label }}</span>
            </RouterLink>
          </div>
        </section>
      </div>
    </div>

    <!-- ROW 3: Full Restored Operational Functions (Ports & Wi-Fi | Procd Services | AdBlock & Hardware) -->
    <div class="shrink-0 grid grid-cols-1 lg:grid-cols-3 gap-3">
      <!-- 1. Network Ports & Wi-Fi -->
      <section class="liquid-card flex flex-col gap-2">
        <div class="flex items-center justify-between gap-2">
          <h3 class="liquid-section-title">Cổng mạng &amp; Wi-Fi</h3>
          <RouterLink to="/wireless" class="liquid-link text-[12.5px] font-semibold">Chi tiết →</RouterLink>
        </div>
        <div class="flex flex-col gap-1.5">
          <div v-for="iface in network.interfaces.filter(i => i.name !== 'lo').slice(0, 3)" :key="iface.name" class="liquid-subrow">
            <div class="flex items-center gap-2 min-w-0">
              <span class="mono font-bold text-[12.5px] min-w-[48px]">{{ iface.name }}</span>
              <span class="mono text-[12px] opacity-75 truncate">{{ iface.ipv4 || (iface.type === 'lan' ? 'LAN Bridge' : 'Chưa có IP') }}</span>
            </div>
            <span class="liquid-badge" :class="iface.up ? 'ok' : 'off'">{{ iface.up ? 'UP' : 'DOWN' }}</span>
          </div>
          <div v-for="r in radios" :key="r.device" class="liquid-subrow">
            <div class="flex items-center gap-2 min-w-0">
              <span class="mono font-bold text-[12.5px] min-w-[48px]">{{ r.band }}</span>
              <span class="text-[12.5px] truncate">SSID {{ r.ssid || 'OpenWrt' }} · CH {{ r.channel || 'Auto' }}</span>
            </div>
            <span class="liquid-badge" :class="r.enabled ? 'ok' : 'off'">{{ r.enabled ? 'BẬT' : 'TẮT' }}</span>
          </div>
        </div>
      </section>

      <!-- 2. Procd System Services -->
      <section class="liquid-card flex flex-col gap-2">
        <div class="flex items-center justify-between gap-2">
          <h3 class="liquid-section-title">Dịch vụ hệ thống (Procd)</h3>
          <span class="liquid-chip mono">{{ services.length }} dịch vụ</span>
        </div>
        <div class="grid grid-cols-2 gap-1.5">
          <div v-for="s in services.slice(0, 6)" :key="s.name" class="liquid-subrow">
            <div class="flex items-center gap-2 min-w-0">
              <span class="w-2 h-2 rounded-full shrink-0" :class="s.running ? 'bg-emerald-400' : 'bg-rose-400'" aria-hidden="true"></span>
              <div class="min-w-0">
                <div class="mono font-semibold text-[12.5px] truncate">{{ s.name }}</div>
                <div class="mono text-[11px] opacity-65">{{ s.pid ? `PID ${s.pid}` : 'Đã dừng' }}</div>
              </div>
            </div>
            <button
              v-if="s.name !== 'r3p-api'"
              type="button"
              class="liquid-restart-btn"
              title="Khởi động lại dịch vụ"
              :aria-label="`Khởi động lại dịch vụ ${s.name}`"
              @click="quickServiceRestart(s.name)"
            >
              ↻
            </button>
          </div>
        </div>
      </section>

      <!-- 3. AdBlock Shield & Hardware Specs -->
      <section class="liquid-card flex flex-col gap-2">
        <div class="flex items-center justify-between gap-2">
          <h3 class="liquid-section-title">AdBlock &amp; Phần cứng</h3>
          <RouterLink to="/adblock" class="liquid-link text-[12.5px] font-semibold">Cài đặt →</RouterLink>
        </div>
        <div class="liquid-subrow">
          <div class="flex items-center gap-2">
            <span class="w-2 h-2 rounded-full" :class="adblockEnabled ? 'bg-emerald-400' : 'bg-amber-400'" aria-hidden="true"></span>
            <span class="font-semibold text-[13px]">Lá chắn DNS</span>
            <span class="liquid-badge" :class="adblockEnabled ? 'ok' : 'off'">{{ adblockEnabled ? 'Đang bật' : 'Đã tắt' }}</span>
          </div>
          <span class="mono text-[12px] opacity-85 font-semibold">{{ adblockRules.toLocaleString() }} quy tắc</span>
        </div>
        <div class="liquid-spec-grid">
          <div><span>Bo mạch</span><b>{{ system.hardware || '—' }}</b></div>
          <div><span>Kiến trúc</span><b>{{ system.arch || '—' }}</b></div>
          <div><span>Kernel</span><b>{{ system.kernel || '—' }}</b></div>
          <div><span>Firmware</span><b>{{ system.firmwareVersion || '—' }}</b></div>
        </div>
      </section>
    </div>
  </div>
</template>
