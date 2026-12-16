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

export interface ServiceItem {
  name: string
  running: boolean
  enabled: boolean
  pid: number
  memory_kb: number
  description: string
}

export interface RadioItem {
  device: string
  band: string
  chip: string
  enabled: boolean
  ssid: string
  channel: string
  htmode: string
  encryption: string
}

export interface DiskVolume {
  device: string
  mount_point: string
  label: string
  total_kb: number
  used_kb: number
  avail_kb: number
  percent: number
}

export const DASHBOARD_QUICK_ACTIONS = [
  { to: '/system', icon: '⚙', tone: 'slate', label: 'Hệ thống', iconPath: 'M9 3v2m6-2v2M9 19v2m6-2v2M5 9H3m2 6H3m18-6h-2m2 6h-2M7 19h10a2 2 0 002-2V7a2 2 0 00-2-2H7a2 2 0 00-2 2v10a2 2 0 002 2zM9 9h6v6H9V9z' },
  { to: '/access', icon: '👤', tone: 'violet', label: 'Tài khoản', iconPath: 'M15 7a2 2 0 012 2m4 0a6 6 0 01-7.743 5.743L11 17H9v2H7v2H4a1 1 0 01-1-1v-2.586a1 1 0 01.293-.707l5.964-5.964A6 6 0 1121 9z' },
  { to: '/firewall', icon: '🛡', tone: 'amber', label: 'Tường lửa', iconPath: 'M9 12l2 2 4-4m5.618-4.016A11.955 11.955 0 0112 2.944a11.955 11.955 0 01-8.618 3.04A12.02 12.02 0 003 9c0 5.591 3.824 10.29 9 11.622 5.176-1.332 9-6.03 9-11.622 0-1.042-.133-2.052-.382-3.016z' },
  { to: '/ai', icon: '✨', tone: 'indigo', label: 'AI & Telegram', iconPath: 'M9.75 17L9 20l-1 1h8l-1-1-.75-3M3 13h18M5 17h14a2 2 0 002-2V5a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z' },
  { to: '/downloads', icon: '⬇', tone: 'sky', label: 'Tải xuống', iconPath: 'M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4' },
  { to: '/apps', icon: '🧩', tone: 'emerald', label: 'Ứng dụng', iconPath: 'M4 5a1 1 0 011-1h14a1 1 0 011 1v2a1 1 0 01-1 1H5a1 1 0 01-1-1V5zM4 13a1 1 0 011-1h6a1 1 0 011 1v6a1 1 0 01-1 1H5a1 1 0 01-1-1v-6zM16 13a1 1 0 011-1h2a1 1 0 011 1v6a1 1 0 01-1 1h-2a1 1 0 01-1-1v-6z' },
] as const

export function useDashboardData() {
  const system = useSystemStore()
  const network = useNetworkStore()
  const prefs = useUiPreferences()
  const { t } = prefs

  const services = ref<ServiceItem[]>([])
  const radios = ref<RadioItem[]>([])
  const volumes = ref<DiskVolume[]>([])
  const recentLogs = ref<string[]>([])
  const clearingLogs = ref(false)
  const adblockEnabled = ref(false)
  const adblockRules = ref(0)
  const adblockBlocked = ref(0)
  const dashboardError = ref('')
  const idleTimeoutMins = ref(10)
  const settingStandby = ref(false)
  const loading = ref(false)
  const actionNotice = ref<string | null>(null)

  const cpuHistory = ref<number[]>([])
  const ramHistory = ref<number[]>([])
  const rxHistory = ref<number[]>([])
  const txHistory = ref<number[]>([])

  let pollTimer: ReturnType<typeof setInterval> | null = null

  const glassGreeting = computed(() => {
    const hour = new Date().getHours()
    if (hour < 11) return 'Chào buổi sáng'
    if (hour < 18) return 'Chào buổi chiều'
    return 'Chào buổi tối'
  })

  const glassDateLabel = computed(() =>
    new Intl.DateTimeFormat('vi-VN', { weekday: 'long', day: '2-digit', month: '2-digit', year: 'numeric' }).format(new Date()),
  )

  const cpuTempItem = computed(() => {
    return system.temperatures.find((item) => item.zone === 'soc') || {
      zone: 'soc',
      type: 'CPU / Bo mạch',
      temp_celsius: system.temp || 0,
      status: '—',
    }
  })

  const diskTempItem = computed(() => {
    return system.temperatures.find((item) => item.zone === 'usb_disk') || null
  })

  const overlayVol = computed(() => {
    return (
      volumes.value.find((v) => v.mount_point === '/overlay' || (v.device && v.device.includes('overlay'))) ||
      volumes.value.find((v) => v.mount_point === '/') ||
      null
    )
  })
  const usbHddVol = computed(() =>
    volumes.value.find((v) => v.mount_point === '/mnt/sda1' || v.mount_point.startsWith('/mnt/sd')),
  )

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

  function clearActionNotice() {
    actionNotice.value = null
  }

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
    } catch (err: unknown) {
      actionNotice.value = 'Lỗi chuyển chế độ nghỉ: ' + (err instanceof Error ? err.message : String(err))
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
    } catch (err: unknown) {
      actionNotice.value = 'Lỗi lưu: ' + (err instanceof Error ? err.message : String(err))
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

  async function clearLogs() {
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
    } catch (err: unknown) {
      actionNotice.value = 'Lỗi: ' + (err instanceof Error ? err.message : String(err))
      setTimeout(() => { actionNotice.value = null }, 3500)
    } finally {
      clearingLogs.value = false
    }
  }

  async function flushCache() {
    try {
      actionNotice.value = 'Đang giải phóng pagecache, dentries & inodes…'
      await apiRequest('/system/drop-caches', { method: 'POST' })
      await system.refresh()
      actionNotice.value = 'Đã giải phóng bộ đệm RAM hệ thống!'
      setTimeout(() => { actionNotice.value = null }, 3000)
    } catch (err: unknown) {
      actionNotice.value = `Lỗi: ${err instanceof Error ? err.message : String(err)}`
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
    } catch (err: unknown) {
      actionNotice.value = `Lỗi: ${err instanceof Error ? err.message : String(err)}`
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

  return {
    system,
    network,
    prefs,
    t,
    quickActions: DASHBOARD_QUICK_ACTIONS,
    services,
    radios,
    volumes,
    recentLogs,
    clearingLogs,
    adblockEnabled,
    adblockRules,
    adblockBlocked,
    dashboardError,
    glassGreeting,
    glassDateLabel,
    idleTimeoutMins,
    settingStandby,
    cpuTempItem,
    diskTempItem,
    loading,
    actionNotice,
    cpuHistory,
    ramHistory,
    rxHistory,
    txHistory,
    overlayVol,
    usbHddVol,
    overlayPercent,
    overlayPercentLabel,
    overlayBarWidth,
    overlayCapacityText,
    usbHddPercent,
    usbPercentLabel,
    usbBarWidth,
    usbCapacityText,
    totalRxRate,
    totalTxRate,
    netChartMax,
    formatRate,
    formatMB,
    formatStorageKB,
    generatePoints,
    generateAreaPath,
    clearActionNotice,
    refreshDashboard,
    flushCache,
    clearLogs,
    triggerStandbyNow,
    updateIdleTimeout,
    quickServiceRestart,
  }
}

export type DashboardData = ReturnType<typeof useDashboardData>
