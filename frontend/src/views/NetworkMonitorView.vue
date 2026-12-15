<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useNetworkStore } from '@/stores/network'
import { useSystemStore } from '@/stores/system'
import { apiRequest } from '@/services/api'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { confirmAction } from '@/composables/useConfirm'

const { t } = useUiPreferences()

const network = useNetworkStore()
const systemStore = useSystemStore()

interface RouteEntry {
  destination: string
  gateway: string
  device: string
  source: string
  raw: string
}

interface ArpEntry {
  ip: string
  mac: string
  device: string
  flags: string
  vendor: string
}

interface NetworkInterfaceConfig {
  name: string
  label: string
  device: string
  proto: string
  ipaddr: string
  netmask: string
  gateway: string
  dns: string[]
  dns_string?: string
  mtu: string
  metric: string
  macaddr: string
  username: string
  password: string
  dhcp_enabled: boolean
  dhcp_start: string
  dhcp_limit: string
  dhcp_leasetime: string
  live_up: boolean
  live_ipv4: string
  live_mac: string
  live_gateway: string
}

const routes = ref<RouteEntry[]>([])
const dnsServers = ref<string[]>([])
const arpTable = ref<ArpEntry[]>([])
const ifaceConfigs = ref<NetworkInterfaceConfig[]>([])
const defaultGateway = ref('')
const defaultDevice = ref('br-lan')

const showEditGateway = ref(false)
const quickGatewayForm = ref({
  gateway: '',
  device: 'br-lan',
  dns_string: '1.1.1.1 8.8.8.8',
})
const savingGateway = ref(false)

const editingIface = ref<string | null>(null)
const savingIface = ref<string | null>(null)
const notice = ref<string | null>(null)
const errorMsg = ref<string | null>(null)
const loading = ref(false)
const ifaceSectionRef = ref<HTMLElement | null>(null)

function showNotice(msg: string, ms = 3800) {
  notice.value = msg
  errorMsg.value = null
  setTimeout(() => {
    if (notice.value === msg) notice.value = null
  }, ms)
}

function showError(msg: string, ms = 4500) {
  errorMsg.value = msg
  notice.value = null
  setTimeout(() => {
    if (errorMsg.value === msg) errorMsg.value = null
  }, ms)
}

function openEditLan() {
  editingIface.value = 'lan'
  setTimeout(() => {
    ifaceSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }, 50)
}

const pingHost = ref('1.1.1.1')
const pingCount = ref(4)
const pingRunning = ref(false)
const pingOutput = ref('')

const dnsQuery = ref('openwrt.org')
const dnsRunning = ref(false)
const dnsOutput = ref('')

const selectedSpeedTestIface = ref('wwan')
const selectedSpeedServer = ref('auto')
const speedDown = ref<number | null>(null)
const speedUp = ref<number | null>(null)
const speedLatency = ref<number | null>(null)
const speedJitter = ref<number | null>(null)
const speedServer = ref<string>('')
const speedTestedAt = ref<string>('')
const uploadSupported = ref<boolean>(true)
const testingSpeed = ref(false)
let speedAbort: AbortController | null = null

interface SpeedtestChoice {
  name: string
  label: string
  up: boolean
  isDefault: boolean
  ip: string
}

const speedtestChoices = computed<SpeedtestChoice[]>(() => {
  const defaults: SpeedtestChoice[] = [
    { name: 'lan', label: 'LAN / Uplink (br-lan)', up: true, isDefault: true, ip: '' },
    { name: 'wan', label: 'WAN (Cổng Dây RJ45)', up: false, isDefault: false, ip: '' },
    { name: 'wwan', label: 'WWAN (Wi-Fi Thu Sóng)', up: false, isDefault: false, ip: '' },
    { name: 'usbwan', label: 'USBWAN (Modem 4G / USB)', up: false, isDefault: false, ip: '' },
  ]
  const mapped = (ifaceConfigs.value || []).map((it) => {
    const hasIP = Boolean(it.live_ipv4 || it.ipaddr)
    const isUp = Boolean(it.live_up && hasIP)
    const isDef = it.device === defaultDevice.value || (it.name === 'lan' && isUp)
    let label = it.label || it.name.toUpperCase()
    if (it.name === 'lan') label = `LAN / Uplink (${it.device || 'br-lan'})`
    else if (it.name === 'wan') label = `WAN (${it.device || 'wan'})`
    else if (it.name === 'wwan') label = `WWAN (Wi-Fi Thu)`
    else if (it.name === 'usbwan') label = `USBWAN (4G/USB)`
    return {
      name: it.name,
      label,
      up: isUp,
      isDefault: isDef,
      ip: it.live_ipv4 || it.ipaddr || '',
    }
  })
  if (mapped.length === 0) return defaults
  mapped.sort((a, b) => {
    if (a.isDefault !== b.isDefault) return a.isDefault ? -1 : 1
    if (a.up !== b.up) return a.up ? -1 : 1
    return 0
  })
  return mapped
})

function cancelInterfaceSpeedtest() {
  if (speedAbort) {
    speedAbort.abort()
    speedAbort = null
  }
}

onUnmounted(() => {
  cancelInterfaceSpeedtest()
})

async function runInterfaceSpeedtest() {
  if (testingSpeed.value) return
  cancelInterfaceSpeedtest()
  speedAbort = new AbortController()
  testingSpeed.value = true
  try {
    const res = await apiRequest<{
      interface: string
      device: string
      local_ip: string
      server: string
      download_mbps: number
      upload_mbps: number
      upload_supported: boolean
      latency_ms: number
      jitter_ms: number
      tested_at: string
      message: string
    }>(`/network/speedtest?interface=${encodeURIComponent(selectedSpeedTestIface.value)}&server=${encodeURIComponent(selectedSpeedServer.value)}`, {
      method: 'POST',
      signal: speedAbort.signal,
    })
    if (res) {
      if (res.interface) selectedSpeedTestIface.value = res.interface
      speedDown.value = res.download_mbps
      speedUp.value = res.upload_mbps
      speedLatency.value = res.latency_ms
      speedJitter.value = res.jitter_ms
      speedServer.value = res.server || ''
      speedTestedAt.value = res.tested_at || ''
      uploadSupported.value = res.upload_supported !== false
      showNotice(res.message || `Đo tốc độ ${res.interface.toUpperCase()} thành công!`)
    }
  } catch (err: any) {
    if (err?.name === 'AbortError' || String(err?.message || '').toLowerCase().includes('abort')) {
      showNotice('Đã huỷ phiên đo tốc độ mạng')
    } else {
      showError('Lỗi đo tốc độ: ' + (err?.message || err))
    }
  } finally {
    testingSpeed.value = false
    speedAbort = null
  }
}

async function loadNetworkDetails() {
  loading.value = true
  try {
    await network.refreshInterfaces()
    await network.refreshClients()
    const [det, cfgRes] = await Promise.all([
      apiRequest<{
        routes: RouteEntry[]
        dns_servers: string[]
        arp_table: ArpEntry[]
      }>('/network/details').catch(() => null),
      apiRequest<{
        interfaces: NetworkInterfaceConfig[]
        default_gateway: string
        default_device: string
        active_dns: string[]
      }>('/network/interfaces-config').catch(() => null),
    ])

    if (det) {
      routes.value = det.routes || []
      dnsServers.value = det.dns_servers || []
      arpTable.value = det.arp_table || []
    } else {
      showError('Không tải được bảng định tuyến, DNS hoặc ARP từ router. Bấm "Tải lại" để thử lại.')
    }
    if (cfgRes) {
      ifaceConfigs.value = (cfgRes.interfaces || []).map((it) => ({
        ...it,
        dns_string: (it.dns || []).join(' '),
      }))
      const activeChoice = speedtestChoices.value.find((c) => c.isDefault && c.up) || speedtestChoices.value.find((c) => c.up)
      if (activeChoice) {
        selectedSpeedTestIface.value = activeChoice.name
      }
      defaultGateway.value = cfgRes.default_gateway || ''
      defaultDevice.value = cfgRes.default_device || 'br-lan'
      quickGatewayForm.value.gateway = cfgRes.default_gateway || ''
      quickGatewayForm.value.device = cfgRes.default_device || 'br-lan'
      if (cfgRes.active_dns?.length) {
        quickGatewayForm.value.dns_string = cfgRes.active_dns.join(' ')
      }
    } else {
      showError('Không tải được cấu hình giao diện mạng từ router. Bấm "Tải lại" để thử lại.')
    }
  } catch (err: any) {
    showError('Không tải được chi tiết mạng: ' + (err?.message || err))
  } finally {
    loading.value = false
  }
}

async function saveQuickGateway() {
  if (!(await confirmAction({
    title: 'Áp dụng Gateway / DNS',
    message: 'Lưu và áp dụng Default Gateway, cổng định tuyến và DNS mới? Thay đổi có thể làm mất kết nối quản trị tạm thời.',
    confirmLabel: 'Lưu & áp dụng',
    danger: true,
  }))) return
  savingGateway.value = true
  notice.value = null
  errorMsg.value = null
  try {
    const res = await apiRequest<{
      saved: boolean
      message: string
      interfaces: NetworkInterfaceConfig[]
      default_gateway: string
      default_device: string
    }>('/network/interfaces-config', {
      method: 'PUT',
      body: JSON.stringify({
        name: 'gateway_quick',
        gateway: quickGatewayForm.value.gateway,
        device: quickGatewayForm.value.device,
        dns_string: quickGatewayForm.value.dns_string,
      }),
    })
    showNotice(res?.message || 'Đã cập nhật Default Gateway & DNS!')
    showEditGateway.value = false
    setTimeout(async () => {
      await loadNetworkDetails()
      await systemStore.refreshInternet(true)
    }, 1500)
  } catch (err: any) {
    showError('Lỗi lưu Gateway: ' + (err?.message || err))
  } finally {
    savingGateway.value = false
  }
}

async function saveInterfaceConfig(cfg: NetworkInterfaceConfig) {
  if (!(await confirmAction({
    title: `Lưu cấu hình ${cfg.name.toUpperCase()}`,
    message: `Lưu và áp dụng cấu hình cho cổng ${cfg.name.toUpperCase()}? Thay đổi IP/PPPoE/DHCP có thể làm mất kết nối mạng hoặc quản trị tạm thời.`,
    confirmLabel: 'Lưu & áp dụng',
    danger: true,
  }))) return
  savingIface.value = cfg.name
  notice.value = null
  errorMsg.value = null
  try {
    const res = await apiRequest<{
      saved: boolean
      message: string
      interfaces: NetworkInterfaceConfig[]
    }>('/network/interfaces-config', {
      method: 'PUT',
      body: JSON.stringify({
        ...cfg,
        dns_string: cfg.dns_string || (cfg.dns || []).join(' '),
      }),
    })
    editingIface.value = null
    showNotice(res?.message || `Đã lưu cấu hình cổng ${cfg.name.toUpperCase()}!`)
    setTimeout(async () => {
      await loadNetworkDetails()
      await systemStore.refreshInternet(true)
    }, 2000)
  } catch (err: any) {
    showError(`Lỗi lưu cổng ${cfg.name.toUpperCase()}: ` + (err?.message || err))
  } finally {
    savingIface.value = null
  }
}

async function triggerInterfaceAction(name: string, action: 'ifup' | 'ifdown' | 'reload') {
  if (!(await confirmAction({
    title: 'Thao tác giao diện mạng',
    message: action === 'ifdown'
      ? `Ngắt giao diện ${name.toUpperCase()}? Kết nối qua giao diện này sẽ bị gián đoạn.`
      : action === 'reload'
        ? 'Nạp lại toàn bộ stack mạng? Router có thể mất kết nối tạm thời.'
        : `Kết nối lại giao diện ${name.toUpperCase()}?`,
    confirmLabel: action === 'ifdown' ? 'Ngắt' : action === 'reload' ? 'Nạp lại' : 'Kết nối lại',
    danger: action !== 'ifup',
  }))) return
  notice.value = `Đang thực thi ${action} trên interface ${name.toUpperCase()}…`
  try {
    const res = await apiRequest<{ message: string }>('/network/interfaces-config/action', {
      method: 'POST',
      body: JSON.stringify({ name, action }),
    })
    showNotice(res?.message || 'Đã thực thi thành công!')
    setTimeout(async () => {
      await loadNetworkDetails()
      await systemStore.refreshInternet(true)
    }, 2500)
  } catch (err: any) {
    showError('Lỗi thao tác interface: ' + (err?.message || err))
  }
}

async function runPing() {
  if (pingRunning.value || !pingHost.value.trim()) return
  pingRunning.value = true
  pingOutput.value = `Executing ping -c ${pingCount.value} ${pingHost.value} on router…`
  try {
    const res = await apiRequest<{ output: string; success: boolean }>(
      `/system/ping?host=${encodeURIComponent(pingHost.value.trim())}&count=${pingCount.value}`,
    )
    pingOutput.value = res.output || 'No output returned.'
  } catch (err: any) {
    pingOutput.value = 'Ping error: ' + (err?.message || err)
  } finally {
    pingRunning.value = false
  }
}

async function runNslookup() {
  if (dnsRunning.value || !dnsQuery.value.trim()) return
  dnsRunning.value = true
  dnsOutput.value = `Executing nslookup ${dnsQuery.value} on router…`
  try {
    const res = await apiRequest<{ output: string; success: boolean }>(
      `/system/nslookup?host=${encodeURIComponent(dnsQuery.value.trim())}`,
    )
    dnsOutput.value = res.output || 'No output returned.'
  } catch (err: any) {
    dnsOutput.value = 'DNS lookup error: ' + (err?.message || err)
  } finally {
    dnsRunning.value = false
  }
}

function formatBytes(b: number): string {
  if (!b || isNaN(b) || b <= 0) return '0 B'
  if (b < 1024) return `${Math.round(b)} B`
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`
  if (b < 1024 * 1024 * 1024) return `${(b / (1024 * 1024)).toFixed(1)} MB`
  return `${(b / (1024 * 1024 * 1024)).toFixed(2)} GB`
}

onMounted(() => {
  void loadNetworkDetails()
})
</script>

<template>
  <div class="view-shell h-full overflow-y-auto p-3 space-y-3 bg-[var(--bg-base)]">
    <!-- Floating Non-Shifting Notices -->
    <div v-if="notice" class="r3p-toast r3p-toast-success" role="status" aria-live="polite">
      <span class="r3p-toast-text">✓ {{ notice }}</span>
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="notice = null">✕</button>
    </div>
    <div v-if="errorMsg" class="r3p-toast r3p-toast-error" role="status" aria-live="polite">
      <span class="r3p-toast-text">⚠ {{ errorMsg }}</span>
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="errorMsg = null">✕</button>
    </div>

    <!-- Top Status & Quick Gateway / DNS Editor -->
    <div class="grid grid-cols-1 md:grid-cols-4 gap-2.5">
      <div class="stat-mini">
        <div class="flex items-center justify-between">
          <span class="text-[11px] text-gray-400 font-bold uppercase tracking-wider">{{ t('net_lan_ip') }}</span>
          <button
            type="button"
            class="text-[11px] text-sky-400 hover:underline font-bold cursor-pointer"
            @click="openEditLan"
          >
            {{ t('net_edit_lan') }}
          </button>
        </div>
        <div class="mono text-[15px] font-bold text-sky-400 mt-1">
          {{ ifaceConfigs.find(i => i.name === 'lan')?.ipaddr || systemStore.lanIp || '—' }}
        </div>
        <div class="text-[11px] text-gray-500 font-medium">Cầu br-lan (DSA Switch)</div>
      </div>

      <div class="stat-mini">
        <div class="flex items-center justify-between">
          <span class="text-[11px] text-gray-400 font-bold uppercase tracking-wider">Gateway IP mặc định</span>
          <button
            type="button"
            class="text-[11px] text-emerald-400 hover:underline font-bold cursor-pointer"
            @click="showEditGateway = !showEditGateway"
           :aria-expanded="showEditGateway">
            {{ showEditGateway ? '✕ Đóng' : '✎ Sửa Gateway' }}
          </button>
        </div>
        <div class="mono text-[15px] font-bold text-emerald-400 mt-1">
          {{ defaultGateway || ifaceConfigs.find(i => i.name === 'lan')?.gateway || 'Chưa đặt Gateway' }}
        </div>
        <div class="text-[11px] text-gray-500 font-medium">Cổng định tuyến: {{ defaultDevice || 'auto' }}</div>
      </div>

      <div class="stat-mini">
        <div class="flex items-center justify-between">
          <span class="text-[11px] text-gray-400 font-bold uppercase tracking-wider">Máy chủ DNS</span>
          <button
            type="button"
            class="text-[11px] text-purple-400 hover:underline font-bold cursor-pointer"
            @click="showEditGateway = !showEditGateway"
           :aria-expanded="showEditGateway">
            ✎ Sửa DNS
          </button>
        </div>
        <div class="mono text-[15px] font-bold text-purple-400 truncate mt-1">
          {{ dnsServers.length ? dnsServers.join(' · ') : '—' }}
        </div>
        <div class="text-[11px] text-gray-500 font-medium">Đang dùng /etc/resolv.conf</div>
      </div>

      <div class="stat-mini">
        <div class="flex items-center justify-between">
          <span class="text-[11px] text-gray-400 font-bold uppercase tracking-wider">ARP & Giao diện</span>
          <button type="button" class="text-[11px] text-amber-400 hover:underline font-bold cursor-pointer" @click="loadNetworkDetails">↻ Làm mới</button>
        </div>
        <div class="mono text-[15px] font-bold text-amber-400 mt-1">
          {{ network.interfaces.length }} Ifaces · {{ arpTable.length }} ARP
        </div>
        <div class="text-[11px] text-gray-500 font-medium">Netifd & Switch (kernel)</div>
      </div>
    </div>

    <!-- Quick Edit IP Gateway & DNS Panel -->
    <form
      v-if="showEditGateway"
      class="pro-card border border-emerald-500/40 bg-[var(--bg-surface)] space-y-2.5"
      @submit.prevent="saveQuickGateway"
    >
      <div class="pro-card-header">
        <span class="pro-card-title text-emerald-300">🌐 Chỉnh Sửa Nhanh IP Default Gateway & Máy Chủ DNS</span>
        <button type="button" class="text-xs text-gray-400 hover:text-white" @click="showEditGateway = false">✕ Đóng</button>
      </div>
      <div class="grid grid-cols-1 md:grid-cols-3 gap-2.5 text-xs">
        <div>
          <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Địa Chỉ IP Default Gateway (Modem / Router Chính)</label>
          <input
            v-model="quickGatewayForm.gateway"
            type="text"
            class="w-full pro-input mono"
            placeholder="VD: 192.168.1.1 hoặc 192.168.2.254" aria-label="Địa Chỉ IP Default Gateway (Modem / Router Chính)" />
        </div>
        <div>
          <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Cổng Định Tuyến (Uplink Giao diện)</label>
          <select v-model="quickGatewayForm.device" class="w-full pro-input mono" aria-label="Cổng Định Tuyến (Uplink Giao diện)">
            <option value="br-lan">br-lan (Khi nối dây vào cổng LAN)</option>
            <option value="wan">wan (Khi nối dây vào cổng WAN)</option>
            <option value="phy0-sta0">phy0-sta0 (Wi-Fi Client 2.4GHz)</option>
            <option value="phy1-sta0">phy1-sta0 (Wi-Fi Client 5GHz)</option>
            <option value="usb0">usb0 (USB Tethering / 4G)</option>
          </select>
        </div>
        <div>
          <label class="block text-[10.5px] text-gray-400 uppercase mb-1">DNS Servers (Cách nhau bởi khoảng trắng)</label>
          <input
            v-model="quickGatewayForm.dns_string"
            type="text"
            class="w-full pro-input mono"
            placeholder="1.1.1.1 8.8.8.8" aria-label="DNS Servers (Cách nhau bởi khoảng trắng)" />
        </div>
      </div>
      <div class="flex justify-end gap-2 pt-1">
        <button type="button" class="btn-secondary text-xs" @click="showEditGateway = false">Hủy</button>
        <button type="submit" class="btn-primary text-xs" :disabled="savingGateway">
          {{ savingGateway ? 'Đang áp dụng…' : '✓ Lưu & Áp Dụng Gateway / DNS' }}
        </button>
      </div>
    </form>

    <!-- Full LAN / WAN / WWAN / USBWAN Interface Configuration Cards -->
    <div ref="ifaceSectionRef" class="pro-card border border-sky-500/30">
      <div class="pro-card-header flex flex-wrap items-center justify-between gap-2.5">
        <div class="flex items-center gap-2 min-w-0">
        <span class="pro-card-title">Cổng Mạng Vật Lý & Logic (UCI Network)</span>
          <span class="badge badge-blue">4 giao diện</span>
        </div>

        <!-- Inline Speedtest Control Toolbar -->
        <div class="flex flex-wrap items-center gap-2">
          <!-- Interface Selector -->
          <div class="flex items-center gap-1.5 bg-black/40 border border-white/10 rounded-lg px-2 py-1">
            <span class="text-[11px] text-gray-300">Cổng:</span>
            <select
              v-model="selectedSpeedTestIface"
              :disabled="testingSpeed"
              class="bg-transparent text-sky-400 font-bold text-xs mono focus:outline-none cursor-pointer" aria-label="Cổng:">
              <option
                v-for="ch in speedtestChoices"
                :key="ch.name"
                :value="ch.name"
                class="bg-gray-900 text-white"
              >
                {{ ch.label }} {{ ch.up ? '● UP' : '○ DOWN' }}
              </option>
            </select>
          </div>

          <!-- Server Selector -->
          <div class="flex items-center gap-1.5 bg-black/40 border border-white/10 rounded-lg px-2 py-1">
            <span class="text-[11px] text-gray-300">Máy chủ:</span>
            <select
              v-model="selectedSpeedServer"
              :disabled="testingSpeed"
              class="bg-transparent text-emerald-400 font-bold text-xs mono focus:outline-none cursor-pointer" aria-label="Máy chủ:">
              <option value="auto" class="bg-gray-900 text-white">⚡ Tự Động (VNPT/Viettel)</option>
              <option value="vnpt" class="bg-gray-900 text-white">🇻🇳 VNPT-NET TP.HCM</option>
              <option value="viettel" class="bg-gray-900 text-white">🇻🇳 Viettel Network TP.HCM</option>
              <option value="cloudflare" class="bg-gray-900 text-white">🌐 Cloudflare Edge (Quốc Tế)</option>
            </select>
          </div>

          <!-- Speed Display Label -->
          <div
            class="flex flex-wrap items-center gap-2 bg-black/50 border border-emerald-500/30 rounded-lg px-2.5 py-1 text-xs mono"
            :title="speedServer ? `Server: ${speedServer} lúc ${speedTestedAt}` : 'Chưa đo'"
          >
            <span v-if="speedServer" class="text-[10px] px-1.5 py-0.5 rounded bg-emerald-500/20 text-emerald-300 font-sans font-bold">
              {{ speedServer.split(' ')[0] }}
            </span>
            <span class="text-emerald-400 font-extrabold">
              ↓ {{ testingSpeed ? 'Đang đo…' : (speedDown !== null ? `${speedDown.toFixed(1)} Mbps` : '— Mbps') }}
            </span>
            <span class="text-gray-500">·</span>
            <span class="text-sky-400 font-extrabold">
              ↑ {{ testingSpeed ? '…' : (speedUp !== null ? (uploadSupported ? `${speedUp.toFixed(1)} Mbps` : 'N/A') : '— Mbps') }}
            </span>
            <span class="text-gray-500">·</span>
            <span class="text-amber-300 font-semibold">
              Ping {{ speedLatency !== null ? `${speedLatency.toFixed(0)}ms` : '—' }}
              <template v-if="speedJitter !== null">
                <span class="text-gray-400"> (±{{ speedJitter.toFixed(1) }}ms)</span>
              </template>
            </span>
          </div>

          <!-- Test / Cancel Button -->
          <button
            v-if="!testingSpeed"
            type="button"
            class="btn-primary text-xs py-1 px-3 font-bold flex items-center gap-1 cursor-pointer shadow"
            @click="runInterfaceSpeedtest"
          >
            <span>⚡ Test Tốc Độ</span>
          </button>
          <button
            v-else
            type="button"
            class="btn-secondary text-xs py-1 px-3 font-bold text-amber-300 border-amber-500/40"
            @click="cancelInterfaceSpeedtest"
          >
            ✕ Huỷ Đo…
          </button>

          <!-- Reload Button -->
          <button
            type="button"
            class="btn-secondary text-[11px] py-1 px-2.5"
            title="Khởi động lại toàn bộ stack mạng UCI"
            @click="triggerInterfaceAction('all', 'reload')"
          > 🔄 Nạp lại </button>
        </div>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 gap-2.5 items-start">
        <div
          v-for="cfg in ifaceConfigs"
          :key="cfg.name"
          class="p-2.5 rounded bg-black/40 border border-white/10 space-y-1.5 min-w-0"
        >
          <!-- Card Header -->
          <div class="flex flex-wrap items-center justify-between border-b border-white/10 pb-1.5 gap-2">
            <div class="flex items-center gap-2 min-w-0">
              <span
                class="w-2.5 h-2.5 rounded-full shrink-0"
                :class="cfg.live_up ? 'bg-emerald-400 shadow-[0_0_8px_rgba(52,211,153,0.7)]' : 'bg-gray-600'"
              ></span>
              <div class="min-w-0 flex items-baseline gap-1.5">
                <span class="font-bold text-xs text-white uppercase">{{ cfg.name }}</span>
                <span class="text-[11px] text-gray-400 truncate">{{ cfg.label }}</span>
                <span class="text-[10px] text-gray-500 mono">({{ cfg.device }})</span>
              </div>
            </div>
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="badge text-[10px]" :class="cfg.live_up ? 'badge-green' : 'badge-gray'">
                {{ cfg.live_up ? `UP (${cfg.live_ipv4 || 'Đang hoạt động'})` : 'CHỜ SẴN SÀNG' }}
              </span>
              <button
                type="button"
                class="btn-secondary text-[11px] py-0.5 px-2.5 font-medium cursor-pointer"
                @click="editingIface = editingIface === cfg.name ? null : cfg.name"
              >
                {{ editingIface === cfg.name ? '✕ Đóng' : '⚙ Cấu Hình' }}
              </button>
            </div>
          </div>

          <!-- Summary Read View -->
          <div v-if="editingIface !== cfg.name" class="space-y-1.5">
            <div class="grid grid-cols-2 sm:grid-cols-4 gap-2 text-[11px]">
              <div class="min-w-0 bg-white/5 rounded p-1.5 border border-white/5">
                <div class="text-gray-400 text-[10px] uppercase font-semibold">Giao Thức</div>
                <div class="mono font-bold text-sky-400 uppercase truncate">{{ cfg.proto }}</div>
              </div>
              <div class="min-w-0 bg-white/5 rounded p-1.5 border border-white/5">
                <div class="text-gray-400 text-[10px] uppercase font-semibold">Địa chỉ IPv4</div>
                <div class="mono font-bold text-gray-100 truncate">{{ cfg.live_ipv4 || cfg.ipaddr || 'DHCP Auto' }}</div>
              </div>
              <div class="min-w-0 bg-white/5 rounded p-1.5 border border-white/5">
                <div class="text-gray-400 text-[10px] uppercase font-semibold">Gateway</div>
                <div class="mono font-bold text-emerald-400 truncate">{{ cfg.gateway || defaultGateway || 'Auto' }}</div>
              </div>
              <div class="min-w-0 bg-white/5 rounded p-1.5 border border-white/5">
                <div class="text-gray-400 text-[10px] uppercase font-semibold">DNS / DHCP</div>
                <div class="mono font-bold text-purple-300 truncate">
                  {{ cfg.name === 'lan' ? (cfg.dhcp_enabled ? `DHCP .${cfg.dhcp_start}` : 'DHCP TẮT') : ((cfg.dns || []).join(', ') || 'Auto DNS') }}
                </div>
              </div>
            </div>

            <div class="flex items-center justify-end gap-1.5 pt-1 border-t border-white/5">
              <button
                type="button"
                class="btn-secondary text-[10.5px] py-0.5 px-2 mono"
                @click="triggerInterfaceAction(cfg.name, 'ifup')"
              >
                ↻ Kết nối lại (ifup {{ cfg.name }})
              </button>
              <button
                v-if="cfg.name !== 'lan'"
                type="button"
                class="btn-danger text-[10.5px] py-0.5 px-2 mono"
                @click="triggerInterfaceAction(cfg.name, 'ifdown')"
              >
                ⏸ Ngắt (ifdown)
              </button>
            </div>
          </div>

          <!-- Full Edit Form for this Interface -->
          <form v-else class="space-y-2.5 pt-1 text-xs" @submit.prevent="saveInterfaceConfig(cfg)">
            <div class="grid grid-cols-2 sm:grid-cols-3 gap-2">
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Giao Thức (Giao thức)</label>
                <select v-model="cfg.proto" class="w-full pro-input mono" aria-label="Giao Thức (Giao thức)">
                  <option value="static">Static IP (IP Tĩnh)</option>
                  <option value="dhcp">DHCP Client (Nhận IP Tự Động)</option>
                  <option v-if="cfg.name === 'wan'" value="pppoe">PPPoE (Quay số nhà mạng)</option>
                </select>
              </div>

              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Thiết bị vật lý</label>
                <input v-model="cfg.device" type="text" class="w-full pro-input mono" placeholder="br-lan / wan / usb0" aria-label="Thiết bị vật lý" />
              </div>

              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">MTU / Metric</label>
                <div class="flex gap-1">
                  <input v-model="cfg.mtu" type="text" class="w-1/2 pro-input mono" placeholder="1500" title="MTU" aria-label="MTU / Metric" />
                  <input v-model="cfg.metric" type="text" class="w-1/2 pro-input mono" placeholder="10" title="Metric route" aria-label="MTU / Metric" />
                </div>
              </div>
            </div>

            <!-- Static IP Fields -->
            <div v-if="cfg.proto === 'static'" class="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Địa chỉ IPv4</label>
                <input v-model="cfg.ipaddr" type="text" required class="w-full pro-input mono" placeholder="192.168.2.1" aria-label="Địa chỉ IPv4" />
              </div>
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Subnet mask</label>
                <input v-model="cfg.netmask" type="text" required class="w-full pro-input mono" placeholder="255.255.255.0" aria-label="Subnet mask" />
              </div>
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Gateway IPv4</label>
                <input v-model="cfg.gateway" type="text" class="w-full pro-input mono" placeholder="VD: 192.168.1.1 (Tùy chọn)" aria-label="Gateway IPv4" />
              </div>
            </div>

            <!-- DHCP Optional Gateway Override -->
            <div v-else-if="cfg.proto === 'dhcp'" class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Ghi đè Gateway tùy chọn</label>
                <input v-model="cfg.gateway" type="text" class="w-full pro-input mono" placeholder="Để trống nhận tự động từ DHCP" aria-label="Ghi đè Gateway tùy chọn" />
              </div>
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Nhân bản địa chỉ MAC (tùy chọn)</label>
                <input v-model="cfg.macaddr" type="text" class="w-full pro-input mono" placeholder="AA:BB:CC:DD:EE:FF" aria-label="Nhân bản địa chỉ MAC (tùy chọn)" />
              </div>
            </div>

            <!-- PPPoE Fields -->
            <div v-else-if="cfg.proto === 'pppoe'" class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Tài Khoản PPPoE (Username)</label>
                <input v-model="cfg.username" type="text" required class="w-full pro-input mono" placeholder="Tài khoản nhà mạng…" aria-label="Tài Khoản PPPoE (Username)" />
              </div>
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Mật Khẩu PPPoE (Password)</label>
                <input v-model="cfg.password" type="password" class="w-full pro-input mono" placeholder="Mật khẩu…" aria-label="Mật Khẩu PPPoE (Password)" />
              </div>
            </div>

            <!-- Custom DNS Servers -->
            <div>
              <label class="block text-[10px] text-gray-400 uppercase mb-1">Custom DNS Servers (Cách nhau dấu cách)</label>
              <input v-model="cfg.dns_string" type="text" class="w-full pro-input mono" placeholder="1.1.1.1 8.8.8.8" aria-label="Custom DNS Servers (Cách nhau dấu cách)" />
            </div>

            <!-- LAN DHCP Server Config -->
            <div v-if="cfg.name === 'lan'" class="p-2.5 rounded bg-black/40 border border-white/10 space-y-2">
              <label class="flex items-center gap-2 text-xs text-sky-300 font-semibold cursor-pointer">
                <input v-model="cfg.dhcp_enabled" type="checkbox" class="rounded" />
                <span>Bật Máy Chủ Cấp IP Tự Động (DHCP Server trên cổng LAN)</span>
              </label>
              <div v-if="cfg.dhcp_enabled" class="grid grid-cols-3 gap-2">
                <div>
                  <label class="block text-[10px] text-gray-400 uppercase mb-1">IP Bắt Đầu (Khởi động)</label>
                  <input v-model="cfg.dhcp_start" type="number" class="w-full pro-input mono" placeholder="100" aria-label="IP Bắt Đầu (Khởi động)" />
                </div>
                <div>
                  <label class="block text-[10px] text-gray-400 uppercase mb-1">Số Lượng IP (Limit)</label>
                  <input v-model="cfg.dhcp_limit" type="number" class="w-full pro-input mono" placeholder="150" aria-label="Số Lượng IP (Limit)" />
                </div>
                <div>
                  <label class="block text-[10px] text-gray-400 uppercase mb-1">Thời Hạn (Lease Time)</label>
                  <input v-model="cfg.dhcp_leasetime" type="text" class="w-full pro-input mono" placeholder="12h" aria-label="Thời Hạn (Lease Time)" />
                </div>
              </div>
            </div>

            <div class="flex justify-end gap-2 pt-1.5 border-t border-white/10">
              <button type="button" class="btn-secondary text-[11px]" @click="editingIface = null">Hủy</button>
              <button type="submit" class="btn-primary text-[11px]" :disabled="savingIface === cfg.name">
                {{ savingIface === cfg.name ? 'Đang lưu & áp dụng…' : `✓ Lưu Cấu Hình ${cfg.name.toUpperCase()}` }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>

    <!-- Live Network Interfaces Telemetry Table -->
    <div class="pro-card">
      <div class="pro-card-header">
        <span class="pro-card-title">Giao diện mạng trực tiếp (/proc/net/dev & Netifd)</span>
        <button type="button" class="btn-secondary text-[11px] py-1 min-w-[136px]" :disabled="loading" @click="loadNetworkDetails">
          {{ loading ? 'Refreshing…' : 'Refresh Telemetry ↻' }}
        </button>
      </div>

      <div class="overflow-x-auto">
        <table class="pro-table">
          <thead>
            <tr>
              <th>Giao diện</th>
              <th>Loại</th>
              <th>Trạng thái</th>
              <th>Địa chỉ MAC</th>
              <th>Địa chỉ IPv4</th>
              <th>Tổng RX</th>
              <th>Tổng TX</th>
              <th>Tốc độ trực tiếp</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="iface in network.interfaces" :key="iface.name">
              <td class="font-semibold mono text-gray-200">{{ iface.name }}</td>
              <td><span class="badge badge-gray uppercase text-[9.5px]">{{ iface.type }}</span></td>
              <td>
                <span :class="iface.up ? 'badge badge-green' : 'badge badge-gray'">
                  {{ iface.up ? 'UP' : 'DOWN' }}
                </span>
              </td>
              <td class="mono text-gray-400">{{ iface.mac || '—' }}</td>
              <td class="mono text-sky-300">{{ iface.ipv4 || '—' }}</td>
              <td class="mono text-gray-300">{{ formatBytes(iface.rxBytes) }}</td>
              <td class="mono text-gray-300">{{ formatBytes(iface.txBytes) }}</td>
              <td class="mono text-[11px]">
                <span class="text-emerald-400">↓ {{ formatBytes(iface.rxRate) }}/s</span>
                <span class="text-gray-600 mx-1">·</span>
                <span class="text-sky-400">↑ {{ formatBytes(iface.txRate) }}/s</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Network Diagnostics Section (Ping + DNS Lookup) -->
    <div class="grid grid-cols-1 md:grid-cols-2 gap-2.5">
      <div class="pro-card">
        <div class="pro-card-header">
          <span class="pro-card-title">Công cụ chẩn đoán ICMP Ping</span>
        </div>
        <div class="space-y-2">
          <div class="flex items-center gap-2">
            <input
              v-model="pingHost"
              type="text"
              class="pro-input flex-1 mono text-[12px]"
              placeholder="Host hoặc IP (vd: 1.1.1.1 hoặc google.com)"
              @keyup.enter="runPing" aria-label="Host hoặc IP (vd: 1.1.1.1 hoặc google.com)" />
            <select v-model="pingCount" class="pro-input mono text-[12px]" aria-label="Số gói ping">
              <option :value="2">2 gói</option>
              <option :value="4">4 gói</option>
              <option :value="8">8 gói</option>
            </select>
            <button type="button" :disabled="pingRunning" class="btn-primary text-[11.5px] min-w-[92px]" @click="runPing">
              {{ pingRunning ? 'Đang ping…' : 'Chạy ping' }}
            </button>
          </div>
          <pre class="bg-black/50 border border-white/5 rounded p-2 mono text-[10.5px] text-gray-300 h-32 overflow-y-auto leading-tight whitespace-pre-wrap">{{ pingOutput || 'Nhập IP hoặc tên miền rồi bấm Chạy ping.' }}</pre>
        </div>
      </div>

      <div class="pro-card">
        <div class="pro-card-header">
          <span class="pro-card-title">Công cụ tra cứu DNS (nslookup)</span>
        </div>
        <div class="space-y-2">
          <div class="flex items-center gap-2">
            <input
              v-model="dnsQuery"
              type="text"
              class="pro-input flex-1 mono text-[12px]"
              placeholder="Tên miền hoặc IP (vd: openwrt.org)"
              @keyup.enter="runNslookup" aria-label="Tên miền hoặc IP (vd: openwrt.org)" />
            <button type="button" :disabled="dnsRunning" class="btn-primary text-[11.5px] min-w-[104px]" @click="runNslookup">
              {{ dnsRunning ? 'Đang truy vấn…' : 'Tra cứu DNS' }}
            </button>
          </div>
          <pre class="bg-black/50 border border-white/5 rounded p-2 mono text-[10.5px] text-gray-300 h-32 overflow-y-auto leading-tight whitespace-pre-wrap">{{ dnsOutput || 'Nhập tên miền hoặc host rồi bấm Tra cứu DNS.' }}</pre>
        </div>
      </div>
    </div>

    <!-- Routing Table & ARP Table -->
    <div class="grid grid-cols-1 md:grid-cols-2 gap-2.5">
      <div class="pro-card">
        <div class="pro-card-header">
          <span class="pro-card-title">Bảng định tuyến IP (ip route)</span>
        </div>
        <div class="overflow-x-auto max-h-44">
          <table class="pro-table">
            <thead>
              <tr>
                <th>Đích</th>
                <th>Gateway</th>
                <th>Thiết bị</th>
                <th>IP nguồn</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!routes.length">
                <td colspan="4" class="text-center text-gray-500 py-3">Không có route đang hoạt động</td>
              </tr>
              <tr v-for="(r, idx) in routes" :key="idx">
                <td class="mono text-sky-300">{{ r.destination }}</td>
                <td class="mono text-gray-300">{{ r.gateway }}</td>
                <td class="mono text-emerald-400">{{ r.device || '—' }}</td>
                <td class="mono text-gray-400">{{ r.source || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="pro-card">
        <div class="pro-card-header">
          <span class="pro-card-title">Bảng láng giềng ARP (/proc/net/arp)</span>
        </div>
        <div class="overflow-x-auto max-h-44">
          <table class="pro-table">
            <thead>
              <tr>
                <th>Địa chỉ IPv4</th>
                <th>Địa chỉ MAC</th>
                <th>Nhà sản xuất (OUI)</th>
                <th>Giao diện</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!arpTable.length">
                <td colspan="4" class="text-center text-gray-500 py-3">Không tìm thấy láng giềng ARP</td>
              </tr>
              <tr v-for="a in arpTable" :key="a.ip + a.mac">
                <td class="mono text-sky-300">{{ a.ip }}</td>
                <td class="mono text-gray-300">{{ a.mac }}</td>
                <td><span class="badge badge-gray text-[10px]">{{ a.vendor }}</span></td>
                <td class="mono text-emerald-400">{{ a.device }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </div>
</template>
