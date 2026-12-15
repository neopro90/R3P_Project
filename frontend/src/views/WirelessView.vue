<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { apiRequest } from '@/services/api'
import { useSystemStore } from '@/stores/system'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { confirmAction } from '@/composables/useConfirm'

const systemStore = useSystemStore()
const { t } = useUiPreferences()
const scanBandFilter = ref<'ALL' | '5GHz' | '2.4GHz'>('ALL')

interface RadioInfo {
  device: string
  iface_section: string
  band: string
  chip: string
  enabled: boolean
  ssid: string
  encryption: string
  key: string
  channel: string
  htmode: string
  txpower: string
  country: string
}

interface WirelessStation {
  mac: string
  ip: string
  hostname: string
  iface: string
  band: string
  signal: string
  rx_rate?: string
  tx_rate: string
}

interface ScannedNetwork {
  ssid: string
  bssid: string
  channel: number
  band: string
  device: string
  signal_dbm: number
  encryption: string
  security: string
}

interface WirelessClientStatus {
  configured: boolean
  enabled: boolean
  connected: boolean
  device: string
  band: string
  ssid: string
  bssid: string
  encryption: string
  ip_address: string
  signal_dbm: string
  proto?: string
  static_ip?: string
  netmask?: string
  gateway?: string
  dns?: string
}

const radios = ref<RadioInfo[]>([])
const stations = ref<WirelessStation[]>([])
const clientStatus = ref<WirelessClientStatus>({
  configured: false,
  enabled: false,
  connected: false,
  device: 'radio0',
  band: '2.4GHz',
  ssid: '',
  bssid: '',
  encryption: 'psk2',
  ip_address: '',
  signal_dbm: '',
  proto: 'dhcp',
})
const scannedNetworks = ref<ScannedNetwork[]>([])
const scanning = ref(false)
const filteredScannedNetworks = computed(() => {
  if (scanBandFilter.value === 'ALL') return scannedNetworks.value
  return scannedNetworks.value.filter((n) => n.band === scanBandFilter.value)
})
const count5G = computed(() => scannedNetworks.value.filter((n) => n.band === '5GHz').length)
const count24G = computed(() => scannedNetworks.value.filter((n) => n.band === '2.4GHz').length)
const connectingClient = ref(false)
const showClientForm = ref(false)

interface SavedWifiNetwork {
  ssid: string
  bssid?: string
  device: string
  band: string
  channel?: number
  encryption: string
  key?: string
  saved_at: string
  last_connected?: string
  proto?: string
}

const savedNetworks = ref<SavedWifiNetwork[]>([])

async function loadSavedNetworks() {
  try {
    const res = await apiRequest<{ networks: SavedWifiNetwork[] }>('/wireless/saved')
    if (res?.networks) {
      savedNetworks.value = res.networks
    }
  } catch (e) {
    notice.value = 'Không tải được danh sách mạng Wi-Fi đã lưu: ' + (e as Error).message
  }
}

async function forgetSavedNetwork(ssid: string) {
  if (!(await confirmAction({
    title: 'Quên mạng Wi-Fi',
    message: `Bạn có chắc chắn muốn QUÊN mạng Wi-Fi "${ssid}" và xóa mật khẩu đã lưu?`,
    confirmLabel: 'Quên mạng',
    danger: true,
  }))) return
  notice.value = `Đang quên mạng "${ssid}"...`
  try {
    const res = await apiRequest<{ networks: SavedWifiNetwork[]; message: string }>('/wireless/saved/forget', {
      method: 'POST',
      body: JSON.stringify({ ssid }),
    })
    if (res?.networks) {
      savedNetworks.value = res.networks
      showNotice(res.message || `Đã quên mạng "${ssid}"!`)
      await loadWireless()
    }
  } catch (err: any) {
    showNotice('Lỗi quên mạng: ' + (err?.message || err))
  }
}

async function reconnectSavedNetwork(net: SavedWifiNetwork) {
  notice.value = `Đang kết nối lại tới mạng "${net.ssid}"...`
  try {
    const res = await apiRequest<{ message: string }>('/wireless/saved/connect', {
      method: 'POST',
      body: JSON.stringify({ ssid: net.ssid }),
    })
    showNotice(res?.message || `Đang kết nối lại tới "${net.ssid}"...`, 4500)
    setTimeout(() => { void loadWireless(); void loadSavedNetworks() }, 4000)
  } catch (err: any) {
    showNotice('Lỗi kết nối lại: ' + (err?.message || err))
  }
}
const clientForm = ref({
  device: 'radio0',
  ssid: '',
  bssid: '',
  encryption: 'psk2',
  key: '',
  channel: 0,
  enabled: true,
  proto: 'dhcp',
  ipaddr: '',
  netmask: '255.255.255.0',
  gateway: '',
  dns: '1.1.1.1 8.8.8.8',
})

const loading = ref(false)
const savingDevice = ref<string | null>(null)
const restarting = ref(false)
const notice = ref<string | null>(null)
const editingRadio = ref<string | null>(null)
const showClientKey = ref(false)
const showApKey = ref(false)

function showNotice(msg: string, ms = 4000) {
  notice.value = msg
  setTimeout(() => {
    if (notice.value === msg) notice.value = null
  }, ms)
}

async function loadWireless() {
  loading.value = true
  try {
    const [res, cli] = await Promise.all([
      apiRequest<{ radios: RadioInfo[]; stations: WirelessStation[] }>('/wireless'),
      apiRequest<WirelessClientStatus>('/wireless/client').catch(() => null),
    ])
    if (res) {
      radios.value = res.radios || []
      stations.value = res.stations || []
    }
    if (cli) {
      clientStatus.value = cli
      if (cli.configured && !clientForm.value.ssid) {
        clientForm.value.device = cli.device || 'radio0'
        clientForm.value.ssid = cli.ssid || ''
        clientForm.value.bssid = cli.bssid || ''
        clientForm.value.encryption = cli.encryption || 'psk2'
        clientForm.value.proto = cli.proto || 'dhcp'
        clientForm.value.ipaddr = cli.static_ip || ''
        clientForm.value.netmask = cli.netmask || '255.255.255.0'
        clientForm.value.gateway = cli.gateway || ''
        clientForm.value.dns = cli.dns || '1.1.1.1 8.8.8.8'
      }
    }
    void loadSavedNetworks()
  } catch (err: any) {
    notice.value = 'Error loading wireless: ' + (err?.message || err)
  } finally {
    loading.value = false
  }
}

async function scanNearbyWifi(band = 'all') {
  scanning.value = true
  if (band === '5GHz') scanBandFilter.value = '5GHz'
  else if (band === '2.4GHz') scanBandFilter.value = '2.4GHz'
  else scanBandFilter.value = 'ALL'
  notice.value = `Đang quét sóng Wi-Fi xung quanh (${band === 'all' ? '2.4GHz & 5GHz' : band})…`
  try {
    const res = await apiRequest<{ networks: ScannedNetwork[]; count: number }>(`/wireless/scan?band=${band}`)
    scannedNetworks.value = res?.networks || []
    notice.value = `Đã tìm thấy ${scannedNetworks.value.length} mạng Wi-Fi (${count5G.value} mạng 5GHz · ${count24G.value} mạng 2.4GHz)!`
    setTimeout(() => { notice.value = null }, 5000)
  } catch (err: any) {
    notice.value = 'Quét Wi-Fi thất bại: ' + (err?.message || err)
  } finally {
    scanning.value = false
  }
}

function selectNetworkForClient(net: ScannedNetwork) {
  clientForm.value = {
    device: net.device || (net.band === '5GHz' ? 'radio1' : 'radio0'),
    ssid: net.ssid,
    bssid: net.bssid || '',
    encryption: net.encryption || 'psk2',
    key: '',
    channel: net.channel || 0,
    enabled: true,
    proto: clientForm.value.proto || 'dhcp',
    ipaddr: clientForm.value.ipaddr || '',
    netmask: clientForm.value.netmask || '255.255.255.0',
    gateway: clientForm.value.gateway || '',
    dns: clientForm.value.dns || '1.1.1.1 8.8.8.8',
  }
  showClientForm.value = true
}

async function saveAndConnectClient() {
  if (!clientForm.value.ssid.trim()) return
  connectingClient.value = true
  notice.value = `Đang kết nối R3P vào Wi-Fi "${clientForm.value.ssid}" làm cổng WAN (WWAN Client)…`
  try {
    await apiRequest('/wireless/client', {
      method: 'POST',
      body: JSON.stringify(clientForm.value),
    })
    showClientForm.value = false
    showNotice(`Đã cấu hình thu Wi-Fi "${clientForm.value.ssid}"! Đang nhận IP và kiểm tra Internet…`, 4500)
    setTimeout(async () => {
      await loadWireless()
      await systemStore.refreshInternet(true)
    }, 3500)
  } catch (err: any) {
    showNotice('Kết nối Wi-Fi Client thất bại: ' + (err?.message || err))
  } finally {
    connectingClient.value = false
  }
}

async function disconnectClient() {
  if (!(await confirmAction({
    title: 'Ngắt Wi-Fi Client',
    message: 'Ngắt kết nối thu Wi-Fi (WWAN)? Router sẽ quay lại dùng cổng WAN hiện tại và có thể mất Internet tạm thời.',
    confirmLabel: 'Ngắt kết nối',
    danger: true,
  }))) return
  connectingClient.value = true
  notice.value = 'Đang ngắt kết nối Wi-Fi Client (WWAN)…'
  try {
    await apiRequest('/wireless/client', { method: 'DELETE' })
    showNotice('Đã tắt chế độ thu Wi-Fi Client.')
    await loadWireless()
    await systemStore.refreshInternet(true)
  } catch (err: any) {
    showNotice('Lỗi khi tắt Wi-Fi Client: ' + (err?.message || err))
  } finally {
    connectingClient.value = false
  }
}

async function saveRadio(r: RadioInfo, skipDisableConfirm = false) {
  if (!skipDisableConfirm && !r.enabled) {
    const confirmed = await confirmAction({
      title: 'Tắt phát sóng Wi-Fi',
      message: `Tắt phát sóng ${r.band} (${r.ssid})? Tất cả thiết bị đang kết nối qua băng tần này sẽ mất kết nối.`,
      confirmLabel: 'Tắt phát sóng',
      danger: true,
    })
    if (!confirmed) return
  }
  savingDevice.value = r.device
  notice.value = null
  try {
    await apiRequest('/wireless', {
      method: 'PUT',
      body: JSON.stringify({
        device: r.device,
        enabled: r.enabled,
        ssid: r.ssid,
        encryption: r.encryption,
        key: r.key,
        channel: r.channel,
        htmode: r.htmode,
        txpower: r.txpower,
        country: r.country,
      }),
    })
    editingRadio.value = null
    notice.value = `${r.band} (${r.ssid}) saved to UCI and wifi reload triggered!`
    await loadWireless()
    setTimeout(() => { notice.value = null }, 3500)
  } catch (err: any) {
    notice.value = 'Save failed: ' + (err?.message || err)
  } finally {
    savingDevice.value = null
  }
}

async function toggleRadioEnabled(r: RadioInfo) {
  if (r.enabled) {
    const confirmed = await confirmAction({
      title: 'Tắt phát sóng Wi-Fi',
      message: `Tắt phát sóng ${r.band} (${r.ssid})? Tất cả thiết bị đang kết nối qua băng tần này sẽ mất kết nối.`,
      confirmLabel: 'Tắt phát sóng',
      danger: true,
    })
    if (!confirmed) return
  }
  r.enabled = !r.enabled
  await saveRadio(r, true)
}

async function restartWifi() {
  if (!(await confirmAction({
    title: 'Khởi động lại Wi-Fi',
    message: 'Khởi động lại toàn bộ radio Wi-Fi và hostapd? Các thiết bị đang kết nối sẽ mất mạng trong vài giây.',
    confirmLabel: 'Khởi động lại',
    danger: true,
  }))) return
  restarting.value = true
  notice.value = 'Reloading wireless driver & hostapd…'
  try {
    await apiRequest('/wireless/restart', { method: 'POST' })
    await loadWireless()
    notice.value = 'Wireless subsystem reloaded successfully!'
    setTimeout(() => { notice.value = null }, 3000)
  } catch (err: any) {
    notice.value = 'Restart failed: ' + (err?.message || err)
  } finally {
    restarting.value = false
  }
}

onMounted(() => {
  void loadWireless()
})
</script>

<template>
  <div class="view-shell h-full overflow-y-auto p-3 space-y-3 bg-[var(--bg-base)]">
    <!-- Floating Non-Shifting Notice Toast -->
    <div
      v-if="notice"
      class="r3p-toast"
      :class="notice.includes('Lỗi') || notice.includes('thất bại') || notice.includes('failed') || notice.includes('Error') ? 'r3p-toast-error' : 'r3p-toast-info'"
     role="status" aria-live="polite">
      <span class="r3p-toast-text">{{ notice }}</span>
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="notice = null">✕</button>
    </div>

    <!-- Top Wireless Action Bar -->
    <div class="flex flex-wrap items-center justify-between gap-2 bg-[var(--bg-surface)] border border-white/10 rounded px-3 py-1.5">
      <div class="flex items-center gap-2 text-[11.5px] min-w-0">
        <span class="font-semibold text-gray-200">{{ t('wifi_banner') }}</span>
      </div>
      <div class="flex items-center gap-2 shrink-0">
        <button type="button" class="btn-secondary text-[11px] py-1 min-w-[118px]" :disabled="loading" @click="loadWireless">
          {{ loading ? t('btn_loading') : t('btn_refresh') }}
        </button>
        <button type="button" class="btn-primary text-[11px] py-1 min-w-[132px]" :disabled="restarting" @click="restartWifi">
          {{ restarting ? t('wifi_reloading') : t('wifi_reload') }}
        </button>
      </div>
    </div>

    <!-- Wireless Client / Repeater (Thu Wi-Fi Truy Cập Internet) -->
    <div class="pro-card border border-sky-500/30">
      <div class="pro-card-header flex-wrap">
        <div class="flex flex-wrap items-center gap-2 min-w-0">
          <span
            class="w-2.5 h-2.5 rounded-full shrink-0"
            :class="clientStatus.connected ? 'bg-emerald-400 animate-pulse' : clientStatus.enabled ? 'bg-amber-400' : 'bg-gray-500'"
          ></span>
        <span class="pro-card-title">Thu Wi-Fi Làm Internet (STA Client · WWAN)</span>
          <span
            class="badge text-[10px]"
            :class="clientStatus.connected ? 'badge-green' : clientStatus.enabled ? 'badge-orange' : 'badge-gray'"
          >
            {{ clientStatus.connected ? `CONNECTED (${clientStatus.ip_address})` : clientStatus.enabled ? 'ASSOCIATING…' : 'CLIENT TẮT' }}
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-1.5 w-full sm:w-auto">
          <button
            type="button"
            class="btn-primary text-[11px] py-0.5 px-3"
            :disabled="scanning"
            @click="scanNearbyWifi('all')"
          >
            {{ scanning ? 'Đang quét sóng…' : '🔍 Quét Sóng Wi-Fi' }}
          </button>
          <button
            type="button"
            class="btn-secondary text-[11px] py-0.5 px-2.5"
            @click="showClientForm = !showClientForm"
           :aria-expanded="showClientForm">
            {{ showClientForm ? '✕ Đóng Khung Nhập' : '+ Nhập Thủ Công' }}
          </button>
          <button
            v-if="clientStatus.configured && clientStatus.enabled"
            type="button"
            class="btn-danger text-[11px] py-0.5 px-2.5"
            :disabled="connectingClient"
            @click="disconnectClient"
          >
            Ngắt Thu Wi-Fi
          </button>
        </div>
      </div>

      <!-- Current WWAN Status Summary -->
      <div class="grid grid-cols-2 md:grid-cols-5 gap-2 text-xs mb-2">
        <div class="p-2 rounded bg-black/30 border border-white/5">
          <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">SSID nguồn</div>
          <div class="mono font-bold text-sky-300 text-xs truncate mt-0.5">{{ clientStatus.ssid || 'Chưa cấu hình' }}</div>
        </div>
        <div class="p-2 rounded bg-black/30 border border-white/5">
          <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">Radio / Băng tần</div>
          <div class="mono text-gray-200 font-semibold text-xs mt-0.5">{{ clientStatus.configured ? `${clientStatus.band} (${clientStatus.device})` : '—' }}</div>
        </div>
        <div class="p-2 rounded bg-black/30 border border-white/5">
          <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">IP cục bộ WWAN</div>
          <div class="mono text-emerald-400 font-bold text-xs mt-0.5">{{ clientStatus.ip_address || 'DHCP Waiting' }}</div>
        </div>
        <div class="p-2 rounded bg-black/30 border border-white/5">
          <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">Tín hiệu / RSSI</div>
          <div class="mono text-gray-200 font-semibold text-xs mt-0.5">{{ clientStatus.signal_dbm || '—' }}</div>
        </div>
        <div class="p-2 rounded bg-black/30 border border-white/5">
          <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">Bảo mật</div>
          <div class="mono text-purple-300 uppercase font-bold text-xs mt-0.5">{{ clientStatus.encryption || '—' }}</div>
        </div>
      </div>

      <!-- Connect to Upstream Wi-Fi Form -->
      <form
        v-if="showClientForm"
        class="p-3 rounded-lg bg-[var(--bg-surface)] border border-sky-500/40 space-y-2.5 text-[12px] mb-3"
        @submit.prevent="saveAndConnectClient"
      >
        <div class="flex items-center justify-between">
          <span class="font-bold text-sky-300 uppercase text-[11px]">Cấu Hình Thu Sóng Wi-Fi Làm Cổng Ra Internet (WWAN STA)</span>
          <button type="button" class="text-gray-400 hover:text-white text-xs" @click="showClientForm = false">✕ Đóng</button>
        </div>
        <div class="grid grid-cols-1 md:grid-cols-4 gap-2.5">
          <div>
            <label class="block text-[10px] text-gray-400 uppercase mb-1">Băng Tần Thu (Radio)</label>
            <select v-model="clientForm.device" class="w-full pro-input mono" aria-label="Băng Tần Thu (Radio)">
              <option value="radio0">2.4 GHz (radio0)</option>
              <option value="radio1">5 GHz (radio1)</option>
            </select>
          </div>
          <div>
            <label class="block text-[10px] text-gray-400 uppercase mb-1">Tên Wi-Fi Cần Thu (SSID)</label>
            <input v-model="clientForm.ssid" type="text" required class="w-full pro-input mono" placeholder="Nhập tên Wi-Fi gốc…" aria-label="Tên Wi-Fi Cần Thu (SSID)" />
          </div>
          <div>
            <label class="block text-[10px] text-gray-400 uppercase mb-1">Chuẩn Bảo Mật</label>
            <select v-model="clientForm.encryption" class="w-full pro-input mono" aria-label="Chuẩn Bảo Mật">
              <option value="psk2">WPA2-PSK (Phổ biến nhất)</option>
              <option value="psk-mixed">WPA/WPA2 Mixed</option>
              <option value="sae-mixed">WPA2/WPA3 Mixed</option>
              <option value="sae">WPA3-SAE</option>
              <option value="none">Open (Không mật khẩu)</option>
            </select>
          </div>
          <div v-if="clientForm.encryption !== 'none'">
            <label class="block text-[10px] text-gray-400 uppercase mb-1">Mật Khẩu Wi-Fi Gốc</label>
            <div class="flex items-center gap-1.5">
              <input v-model="clientForm.key" :type="showClientKey ? 'text' : 'password'" class="w-full pro-input mono" placeholder="Nhập mật khẩu Wi-Fi…" aria-label="Mật Khẩu Wi-Fi Gốc" />
              <button type="button" class="btn-secondary text-[10.5px] py-1.5 px-2 shrink-0" @click="showClientKey = !showClientKey" :aria-expanded="showClientKey">
                {{ showClientKey ? 'Ẩn' : 'Hiện' }}
              </button>
            </div>
          </div>
        </div>

        <!-- WWAN IP / Gateway Configuration -->
        <div class="grid grid-cols-1 md:grid-cols-5 gap-2.5 pt-2 border-t border-white/10">
          <div>
            <label class="block text-[10px] text-gray-400 uppercase mb-1">Chế Độ Nhận IP (WWAN)</label>
            <select v-model="clientForm.proto" class="w-full pro-input mono" aria-label="Chế Độ Nhận IP (WWAN)">
              <option value="dhcp">DHCP (Nhận IP & Gateway Tự Động)</option>
              <option value="static">Static IP (Tự đặt IP & Gateway)</option>
            </select>
          </div>
          <div v-if="clientForm.proto === 'static'">
            <label class="block text-[10px] text-gray-400 uppercase mb-1">WWAN Địa chỉ IPv4</label>
            <input v-model="clientForm.ipaddr" type="text" class="w-full pro-input mono" placeholder="192.168.1.150" aria-label="WWAN Địa chỉ IPv4" />
          </div>
          <div v-if="clientForm.proto === 'static'">
            <label class="block text-[10px] text-gray-400 uppercase mb-1">Subnet mask</label>
            <input v-model="clientForm.netmask" type="text" class="w-full pro-input mono" placeholder="255.255.255.0" aria-label="Subnet mask" />
          </div>
          <div>
            <label class="block text-[10px] text-gray-400 uppercase mb-1">IP Gateway (Tùy chọn)</label>
            <input v-model="clientForm.gateway" type="text" class="w-full pro-input mono" placeholder="VD: 192.168.1.1 (Auto nếu trống)" aria-label="IP Gateway (Tùy chọn)" />
          </div>
          <div>
            <label class="block text-[10px] text-gray-400 uppercase mb-1">DNS Servers</label>
            <input v-model="clientForm.dns" type="text" class="w-full pro-input mono" placeholder="1.1.1.1 8.8.8.8" aria-label="DNS Servers" />
          </div>
        </div>
        <div class="flex justify-end gap-2 pt-1">
          <button type="button" class="btn-secondary text-[11px]" @click="showClientForm = false">Hủy</button>
          <button type="submit" class="btn-primary text-[11px]" :disabled="connectingClient">
            {{ connectingClient ? 'Đang áp dụng & Kết nối…' : '✓ Kết Nối & Thu Internet Qua Wi-Fi Này' }}
          </button>
        </div>
      </form>

      <!-- Danh Sách Wi-Fi Đã Lưu (Saved Networks) -->
      <div v-if="savedNetworks.length > 0" class="border-t border-white/10 pt-3 space-y-2">
        <div class="flex items-center justify-between px-1">
          <div class="flex items-center gap-2">
            <span class="text-xs font-bold text-gray-200">💾 Mạng Wi-Fi Đã Lưu ({{ savedNetworks.length }})</span>
            <span class="text-[10px] text-gray-500">Tự động kết nối lại hoặc xóa cấu hình</span>
          </div>
          <button type="button" class="btn-secondary text-[10px] py-0.5 px-2" @click="loadSavedNetworks">Làm mới ↻</button>
        </div>
        <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-2">
          <div
            v-for="net in savedNetworks"
            :key="net.ssid"
            class="p-2.5 rounded-lg border bg-black/25 flex items-center justify-between gap-2 min-w-0"
            :class="clientStatus.connected && clientStatus.ssid === net.ssid ? 'border-emerald-500/50 bg-emerald-500/5' : 'border-white/10'"
          >
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="font-bold text-xs truncate" :class="clientStatus.connected && clientStatus.ssid === net.ssid ? 'text-emerald-300' : 'text-gray-200'">{{ net.ssid }}</span>
                <span class="text-[9px] px-1 py-0.2 rounded font-mono font-bold shrink-0" :class="net.band === '5GHz' ? 'bg-purple-500/20 text-purple-300' : 'bg-sky-500/20 text-sky-300'">{{ net.band }}</span>
              </div>
              <div class="text-[10px] text-gray-500 mono truncate">
                {{ net.encryption }} · {{ net.last_connected ? `Đã kết nối: ${net.last_connected}` : `Lưu: ${net.saved_at}` }}
              </div>
            </div>
            <div class="flex items-center gap-1 shrink-0">
              <span v-if="clientStatus.connected && clientStatus.ssid === net.ssid" class="text-[10px] text-emerald-400 font-bold px-1.5 py-0.5 rounded bg-emerald-500/20 border border-emerald-500/40">ĐANG DÙNG</span>
              <button
                v-else
                type="button"
                class="btn-primary text-[10px] py-1 px-2"
                title="Kết nối lại tới mạng này"
                @click="reconnectSavedNetwork(net)"
              >
                Kết Nối
              </button>
              <button
                type="button"
                class="btn-danger text-[10px] py-1 px-2"
                title="Quên mạng này và xóa mật khẩu đã lưu"
                @click="forgetSavedNetwork(net.ssid)"
              >
                Quên
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- Scanned Nearby Wi-Fi Table -->
      <div v-if="scannedNetworks.length > 0" class="overflow-x-auto max-h-72 border-t border-white/10 pt-2">
        <div class="flex items-center justify-between mb-2 px-1">
          <span class="text-[11px] text-gray-400">
            Kết quả quét: <strong class="text-white">{{ scannedNetworks.length }}</strong> mạng
            (<strong class="text-purple-400">{{ count5G }} mạng 5GHz</strong> · <strong class="text-sky-400">{{ count24G }} mạng 2.4GHz</strong>)
          </span>
          <div class="flex items-center gap-1">
            <button
              type="button"
              class="px-2 py-0.5 rounded text-[10.5px] border cursor-pointer"
              :class="scanBandFilter === 'ALL' ? 'bg-sky-500/20 border-sky-500/40 text-sky-300 font-bold' : 'border-white/10 text-gray-400'"
              @click="scanBandFilter = 'ALL'"
            >
              Tất cả ({{ scannedNetworks.length }})
            </button>
            <button
              type="button"
              class="px-2 py-0.5 rounded text-[10.5px] border cursor-pointer"
              :class="scanBandFilter === '5GHz' ? 'bg-purple-500/25 border-purple-500/50 text-purple-300 font-bold' : 'border-white/10 text-gray-400'"
              @click="scanBandFilter = '5GHz'"
            >
              Chỉ 5GHz ({{ count5G }})
            </button>
            <button
              type="button"
              class="px-2 py-0.5 rounded text-[10.5px] border cursor-pointer"
              :class="scanBandFilter === '2.4GHz' ? 'bg-sky-500/20 border-sky-500/40 text-sky-300 font-bold' : 'border-white/10 text-gray-400'"
              @click="scanBandFilter = '2.4GHz'"
            >
              Chỉ 2.4GHz ({{ count24G }})
            </button>
          </div>
        </div>
        <table class="pro-table">
          <thead>
            <tr>
              <th>Tên Wi-Fi (SSID)</th>
              <th>Băng Tần / Kênh</th>
              <th>Cường Độ Sóng</th>
              <th>Bảo Mật</th>
              <th>BSSID (MAC)</th>
              <th>Thao Tác</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="net in filteredScannedNetworks" :key="net.bssid + net.ssid">
              <td class="font-semibold text-gray-100">{{ net.ssid }}</td>
              <td>
                <span class="badge" :class="net.band === '5GHz' ? 'badge-purple' : 'badge-blue'">
                  {{ net.band }} · CH {{ net.channel || 'Auto' }}
                </span>
              </td>
              <td>
                <span
                  class="mono font-semibold"
                  :class="net.signal_dbm >= -65 ? 'text-emerald-400' : net.signal_dbm >= -78 ? 'text-amber-400' : 'text-red-400'"
                >
                  {{ net.signal_dbm }} dBm
                </span>
              </td>
              <td class="mono text-xs text-gray-300">{{ net.security }}</td>
              <td class="mono text-xs text-gray-500">{{ net.bssid }}</td>
              <td>
                <button
                  type="button"
                  class="btn-primary text-[10.5px] py-0.5 px-2.5"
                  @click="selectNetworkForClient(net)"
                >
                  Chọn Thu Wi-Fi Này
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- AP Broadcast Radios Grid -->
    <div class="grid grid-cols-1 md:grid-cols-2 gap-3 items-start">
      <div v-for="r in radios" :key="r.device" class="pro-card">
        <div class="pro-card-header">
          <div class="flex items-center gap-2 min-w-0">
            <span class="w-2.5 h-2.5 rounded-full shrink-0" :class="r.enabled ? 'bg-emerald-400' : 'bg-amber-400'"></span>
        <span class="pro-card-title">{{ r.band }} AP · {{ r.chip }}</span>
          </div>
          <div class="flex items-center gap-1.5 shrink-0">
            <span :class="r.enabled ? 'badge badge-green' : 'badge badge-orange'" class="text-[10px]">
              {{ r.enabled ? 'ĐANG PHÁT SÓNG' : 'ĐANG TẮT' }}
            </span>
            <button
              type="button"
              class="btn-secondary text-[11px] py-0.5 px-2.5 font-medium cursor-pointer"
              @click="editingRadio = editingRadio === r.device ? null : r.device"
            >
              {{ editingRadio === r.device ? '✕ Đóng' : '⚙ Cấu Hình' }}
            </button>
          </div>
        </div>

        <!-- Read-Only Summary View -->
        <div v-if="editingRadio !== r.device" class="space-y-1.5 text-xs">
          <div class="grid grid-cols-2 gap-2">
            <div class="bg-black/30 border border-white/5 rounded p-2">
              <div class="text-[10px] text-gray-400 uppercase font-semibold">Tên Wi-Fi (SSID)</div>
              <div class="mono font-bold text-sky-400 text-[13px] truncate mt-0.5">{{ r.ssid }}</div>
            </div>
            <div class="bg-black/30 border border-white/5 rounded p-2">
              <div class="text-[10px] text-gray-400 uppercase font-semibold">Bảo Mật (Mã hoá)</div>
              <div class="mono font-bold text-emerald-400 uppercase text-xs truncate mt-0.5">{{ r.encryption }}</div>
            </div>
          </div>

          <div class="grid grid-cols-3 gap-2">
            <div class="bg-black/30 border border-white/5 rounded p-1.5">
              <div class="text-[10px] text-gray-400 uppercase font-semibold">Kênh (Kênh)</div>
              <div class="mono font-semibold text-gray-100 text-xs mt-0.5">CH {{ r.channel }} ({{ r.htmode }})</div>
            </div>
            <div class="bg-black/30 border border-white/5 rounded p-1.5">
              <div class="text-[10px] text-gray-400 uppercase font-semibold">Công Suất</div>
              <div class="mono font-semibold text-gray-100 text-xs mt-0.5">{{ r.txpower }} dBm</div>
            </div>
            <div class="bg-black/30 border border-white/5 rounded p-1.5">
              <div class="text-[10px] text-gray-400 uppercase font-semibold">Phần Cứng</div>
              <div class="mono font-semibold text-gray-400 text-xs mt-0.5 truncate">{{ r.device }}/{{ r.iface_section }}</div>
            </div>
          </div>

          <div class="pt-1.5 border-t border-white/5 flex justify-end">
            <button
              type="button"
              class="text-[11px] py-1 px-3 rounded font-medium cursor-pointer transition-colors"
              :class="r.enabled ? 'btn-danger' : 'btn-primary'"
              :disabled="savingDevice === r.device"
              @click="toggleRadioEnabled(r)"
            >
              {{ r.enabled ? 'Tắt Phát Sóng (Tắt AP)' : 'Bật Phát Sóng (Bật AP)' }}
            </button>
          </div>
        </div>

        <!-- Editable Configuration Form -->
        <form v-else class="space-y-2.5 text-[12px]" @submit.prevent="saveRadio(r)">
          <div class="grid grid-cols-2 gap-2">
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Tên SSID</label>
              <input v-model="r.ssid" type="text" required class="w-full pro-input mono" aria-label="Tên SSID" />
            </div>
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Trạng thái radio</label>
              <select v-model="r.enabled" class="w-full pro-input" aria-label="Trạng thái radio">
                <option :value="true">Bật (phát sóng)</option>
                <option :value="false">Tắt (radio tắt)</option>
              </select>
            </div>
          </div>

          <div class="grid grid-cols-3 gap-2">
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Kênh</label>
              <input v-model="r.channel" type="text" class="w-full pro-input mono" placeholder="auto, 1, 6, 36, 149" aria-label="Kênh" />
            </div>
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Chế độ HT</label>
              <select v-model="r.htmode" class="w-full pro-input mono" aria-label="Chế độ HT">
                <option value="HT20">HT20 (20MHz)</option>
                <option value="HT40">HT40 (40MHz)</option>
                <option v-if="r.device === 'radio1'" value="VHT80">VHT80 (80MHz AC)</option>
              </select>
            </div>
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Công suất phát (dBm)</label>
              <input v-model="r.txpower" type="number" min="5" max="23" class="w-full pro-input mono" aria-label="Công suất phát (dBm)" />
            </div>
          </div>

          <div class="grid grid-cols-2 gap-2">
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Mã hoá</label>
              <select v-model="r.encryption" class="w-full pro-input mono" aria-label="Mã hoá">
                <option value="none">Mở (không mật khẩu)</option>
                <option value="psk2">WPA2-PSK (CCMP)</option>
                <option value="psk-mixed">WPA/WPA2 Mixed</option>
                <option value="sae-mixed">WPA2/WPA3 Mixed</option>
              </select>
            </div>
            <div v-if="r.encryption !== 'none'">
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Mật khẩu Wi-Fi (tối thiểu 8 ký tự · giữ nguyên để không đổi)</label>
              <div class="flex items-center gap-1.5">
                <input v-model="r.key" :type="showApKey ? 'text' : 'password'" minlength="4" class="w-full pro-input mono" placeholder="Nhập mật khẩu mới hoặc giữ nguyên" aria-label="Mật khẩu Wi-Fi (tối thiểu 8 ký tự · giữ nguyên để không đổi)" />
                <button type="button" class="btn-secondary text-[10.5px] py-1.5 px-2 shrink-0" @click="showApKey = !showApKey" :aria-expanded="showApKey">
                  {{ showApKey ? 'Ẩn' : 'Hiện' }}
                </button>
              </div>
            </div>
          </div>

          <div class="pt-2 border-t border-white/5 flex justify-end gap-2">
            <button type="button" class="btn-secondary text-[11px]" @click="editingRadio = null"> Hủy </button>
            <button type="submit" class="btn-primary text-[11px]" :disabled="savingDevice === r.device">
              {{ savingDevice === r.device ? 'Saving & Reloading…' : 'Lưu & Apply to Router' }}
            </button>
          </div>
        </form>
      </div>
    </div>

    <!-- Connected Wireless Stations -->
    <div class="pro-card">
      <div class="pro-card-header">
        <span class="pro-card-title">Thiết bị Wi-Fi đang kết nối ({{ stations.length }})</span>
      </div>

      <div class="overflow-x-auto">
        <table class="pro-table">
          <thead>
            <tr>
              <th>Tên máy</th>
              <th>Địa chỉ IP</th>
              <th>Địa chỉ MAC</th>
              <th>Giao diện / Băng tần</th>
              <th>Cường độ tín hiệu (RSSI)</th>
              <th>Tốc độ PHY</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!stations.length">
              <td colspan="6" class="text-center text-gray-500 py-4"> Chưa có thiết bị Wi-Fi nào kết nối. Hãy bật một radio ở trên để nhận thiết bị. </td>
            </tr>
            <tr v-for="c in stations" :key="c.mac">
              <td class="font-medium text-gray-200">{{ c.hostname }}</td>
              <td class="mono text-sky-300">{{ c.ip }}</td>
              <td class="mono text-gray-400">{{ c.mac }}</td>
              <td><span class="badge badge-blue text-[10px] mono">{{ c.iface }} ({{ c.band }})</span></td>
              <td class="mono text-emerald-400">{{ c.signal }}</td>
              <td class="mono text-gray-300">↑ {{ c.tx_rate || '—' }} <span v-if="c.rx_rate" class="text-sky-400">· ↓ {{ c.rx_rate }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
