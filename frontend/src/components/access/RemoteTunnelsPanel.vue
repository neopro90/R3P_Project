<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { apiRequest } from '@/services/api'
import { copyToClipboard } from '@/composables/useClipboard'
import { confirmAction } from '@/composables/useConfirm'

interface WireGuardPeer {
  name: string
  public_key: string
  endpoint: string
  allowed_ips: string
  latest_handshake: number
  persistent_keepalive: string
  rx_bytes: number
  tx_bytes: number
  online: boolean
}

interface WireGuardInterface {
  name: string
  up: boolean
  public_key: string
  listen_port: number
  addresses: string[]
  total_rx_bytes: number
  total_tx_bytes: number
  peers: WireGuardPeer[]
}

interface CloudflaredStatus {
  installed: boolean
  running: boolean
  version: string
  service_name: string
  config_path: string
  tunnel_id: string
  ingress: { hostname: string; service: string }[]
}

interface TailscalePeer {
  hostname: string
  dns_name: string
  ips: string[]
  os: string
  online: boolean
  relay: string
  cur_addr: string
  rx_bytes: number
  tx_bytes: number
  last_seen: string
}

interface TailscaleStatus {
  installed: boolean
  running: boolean
  backend_state: string
  hostname: string
  dns_name: string
  self_ips: string[]
  total_rx_bytes: number
  total_tx_bytes: number
  peers: TailscalePeer[]
}

interface TunnelsResponse {
  timestamp: number
  wireguard: {
    installed: boolean
    tools_installed: boolean
    kernel_loaded: boolean
    configured: boolean
    interfaces: WireGuardInterface[]
  }
  cloudflared: CloudflaredStatus
  tailscale: TailscaleStatus
}

const data = ref<TunnelsResponse | null>(null)
const loading = ref(false)
const autoRefresh = ref(true)
const msg = ref('')
const errMsg = ref('')

const newPeerName = ref('')
const addingPeer = ref(false)
const generatedConf = ref<{ name: string; allowed_ips: string; config: string; qr_data_url?: string } | null>(null)
const togglingIface = ref(false)

let timer: ReturnType<typeof setInterval> | null = null

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let i = 0
  let v = bytes
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(2)} ${units[i]}`
}

function formatHandshake(unixSec: number): string {
  if (!unixSec || unixSec <= 0) return 'Chưa bắt tay'
  const now = data.value?.timestamp || Math.floor(Date.now() / 1000)
  const diff = Math.max(0, now - unixSec)
  if (diff < 60) return `${diff} giây trước`
  if (diff < 3600) return `${Math.floor(diff / 60)} phút trước`
  if (diff < 86400) return `${Math.floor(diff / 3600)} giờ trước`
  return `${Math.floor(diff / 86400)} ngày trước`
}

async function fetchTunnels(quiet = false) {
  if (!quiet) loading.value = true
  try {
    const res = await apiRequest<TunnelsResponse>('/access/tunnels')
    data.value = res
  } catch (e: any) {
    if (!quiet) errMsg.value = e?.message || 'Không thể tải trạng thái tunnel'
  } finally {
    if (!quiet) loading.value = false
  }
}

async function toggleWgInterface(iface: WireGuardInterface) {
  togglingIface.value = true
  errMsg.value = ''
  try {
    await apiRequest('/access/tunnels/wireguard/toggle', {
      method: 'POST',
      body: JSON.stringify({ interface: iface.name, action: iface.up ? 'down' : 'up' }),
    })
    await fetchTunnels(true)
  } catch (e: any) {
    errMsg.value = e?.message || 'Lỗi bật/tắt WireGuard'
  } finally {
    togglingIface.value = false
  }
}

async function addWireGuardPeer(ifaceName = 'wg0') {
  addingPeer.value = true
  errMsg.value = ''
  msg.value = ''
  try {
    const res = await apiRequest<{ name: string; allowed_ips: string; config: string; qr_data_url?: string }>('/access/tunnels/wireguard/peer', {
      method: 'POST',
      body: JSON.stringify({ interface: ifaceName, name: newPeerName.value.trim() }),
    })
    generatedConf.value = res
    newPeerName.value = ''
    msg.value = `Đã tạo client "${res.name}" (${res.allowed_ips})`
    await fetchTunnels(true)
  } catch (e: any) {
    errMsg.value = e?.message || 'Không thể thêm WireGuard client'
  } finally {
    addingPeer.value = false
  }
}

async function deleteWireGuardPeer(ifaceName: string, peer: WireGuardPeer) {
  if (!(await confirmAction({ title: 'Xóa WireGuard Client', message: `Xóa client "${peer.name}" (${peer.allowed_ips})?`, confirmLabel: 'Xóa', danger: true }))) {
    return
  }
  errMsg.value = ''
  try {
    await apiRequest('/access/tunnels/wireguard/peer', {
      method: 'DELETE',
      body: JSON.stringify({ interface: ifaceName, public_key: peer.public_key }),
    })
    msg.value = `Đã xóa client "${peer.name}"`
    await fetchTunnels(true)
  } catch (e: any) {
    errMsg.value = e?.message || 'Không thể xóa peer'
  }
}

async function copyConf() {
  if (!generatedConf.value) return
  if (await copyToClipboard(generatedConf.value.config)) {
    msg.value = 'Đã sao chép cấu hình WireGuard (.conf)!'
    setTimeout(() => { msg.value = '' }, 2500)
  }
}

function downloadConf() {
  if (!generatedConf.value) return
  const blob = new Blob([generatedConf.value.config], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `${generatedConf.value.name.replace(/[^a-zA-Z0-9_-]/g, '_')}.conf`
  a.click()
  URL.revokeObjectURL(url)
}

onMounted(() => {
  fetchTunnels()
  timer = setInterval(() => {
    if (autoRefresh.value) fetchTunnels(true)
  }, 5000)
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="pro-card space-y-4">
    <div class="pro-card-header flex-wrap gap-2">
      <div class="flex flex-wrap items-center gap-2">
        <span class="pro-card-title">🛡️ Giám Sát Tunnel &amp; VPN (WireGuard · Cloudflare · Tailscale)</span>
        <span v-if="data?.wireguard?.installed" class="badge badge-green text-[10px]">WireGuard</span>
        <span v-if="data?.cloudflared?.installed" class="badge text-[10px]" :class="data.cloudflared.running ? 'badge-green' : 'badge-amber'">Cloudflared</span>
        <span v-if="data?.tailscale?.installed" class="badge text-[10px]" :class="data.tailscale.running ? 'badge-green' : 'badge-amber'">Tailscale</span>
      </div>
      <div class="flex items-center gap-2 text-xs">
        <label class="flex items-center gap-1.5 cursor-pointer text-gray-400">
          <input v-model="autoRefresh" type="checkbox" class="rounded accent-emerald-500" />
          <span>Tự động 5s</span>
        </label>
        <button type="button" class="btn-secondary text-xs py-1 px-2.5" :disabled="loading" @click="fetchTunnels()">
          {{ loading ? 'Đang tải…' : '🔄 Làm mới' }}
        </button>
      </div>
    </div>

    <div v-if="msg" class="p-2.5 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-emerald-300 text-xs">✅ {{ msg }}</div>
    <div v-if="errMsg" class="p-2.5 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-300 text-xs">⚠️ {{ errMsg }}</div>

    <!-- Auto-Detected Plugin Summary Pills -->
    <div v-if="data" class="grid grid-cols-1 md:grid-cols-3 gap-2.5 text-xs">
      <div class="rounded-xl border p-3 flex items-center justify-between" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div>
          <div class="font-bold">WireGuard Kernel VPN</div>
          <div class="text-[11px] text-gray-400">
            {{ data.wireguard.installed ? `${data.wireguard.interfaces?.length || 0} interface · port ${data.wireguard.interfaces?.[0]?.listen_port || 51820}/UDP` : 'Chưa cài (cài từ trang Ứng dụng)' }}
          </div>
        </div>
        <span class="badge" :class="data.wireguard.interfaces?.some(i => i.up) ? 'badge-green' : (data.wireguard.installed ? 'badge-amber' : 'badge-gray')">
          {{ data.wireguard.interfaces?.some(i => i.up) ? 'ONLINE' : (data.wireguard.installed ? 'ĐÃ CÀI' : 'CHƯA CÀI') }}
        </span>
      </div>

      <div class="rounded-xl border p-3 flex items-center justify-between" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div>
          <div class="font-bold">Cloudflare Tunnel</div>
          <div class="text-[11px] text-gray-400">
            {{ data.cloudflared.installed ? (data.cloudflared.version || 'cloudflared') : 'Chưa cài (cài từ trang Ứng dụng)' }}
          </div>
        </div>
        <span class="badge" :class="data.cloudflared.running ? 'badge-green' : (data.cloudflared.installed ? 'badge-amber' : 'badge-gray')">
          {{ data.cloudflared.running ? 'RUNNING' : (data.cloudflared.installed ? 'STOPPED' : 'CHƯA CÀI') }}
        </span>
      </div>

      <div class="rounded-xl border p-3 flex items-center justify-between" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div>
          <div class="font-bold">Tailscale Mesh VPN</div>
          <div class="text-[11px] text-gray-400">
            {{ data.tailscale.installed ? (data.tailscale.backend_state || (data.tailscale.running ? 'Running' : 'Installed')) : 'Chưa cài (cài từ trang Ứng dụng)' }}
          </div>
        </div>
        <span class="badge" :class="data.tailscale.running ? 'badge-green' : (data.tailscale.installed ? 'badge-amber' : 'badge-gray')">
          {{ data.tailscale.running ? 'ONLINE' : (data.tailscale.installed ? 'STOPPED' : 'CHƯA CÀI') }}
        </span>
      </div>
    </div>

    <!-- WireGuard Live Monitor & Peer Manager -->
    <div v-if="data?.wireguard?.installed" class="space-y-3">
      <div v-for="iface in data.wireguard.interfaces" :key="iface.name" class="rounded-xl border p-3 space-y-3" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2 text-xs">
            <span class="font-bold text-sm mono">{{ iface.name }}</span>
            <span class="badge" :class="iface.up ? 'badge-green' : 'badge-gray'">{{ iface.up ? 'UP' : 'DOWN' }}</span>
            <span v-if="iface.listen_port" class="text-gray-400 mono">UDP/{{ iface.listen_port }}</span>
            <span v-if="iface.addresses?.length" class="text-sky-300 mono">{{ iface.addresses.join(', ') }}</span>
          </div>
          <div class="flex flex-wrap items-center gap-3 text-xs">
            <span class="text-emerald-300 mono">↓ RX: {{ formatBytes(iface.total_rx_bytes) }}</span>
            <span class="text-amber-300 mono">↑ TX: {{ formatBytes(iface.total_tx_bytes) }}</span>
            <button type="button" class="btn-secondary text-[11px] py-1 px-2.5" :disabled="togglingIface" @click="toggleWgInterface(iface)">
              {{ iface.up ? '⏹ Tắt ' + iface.name : '▶ Bật ' + iface.name }}
            </button>
          </div>
        </div>

        <div v-if="iface.public_key" class="text-[11px] text-gray-400 mono break-all">
          Public Key: <span class="text-gray-200">{{ iface.public_key }}</span>
        </div>

        <!-- Peers Table -->
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead>
              <tr class="border-b border-white/10 text-[10px] uppercase text-gray-400">
                <th class="py-1.5 pr-3">Client / Peer</th>
                <th class="py-1.5 pr-3">Allowed IPs</th>
                <th class="py-1.5 pr-3">Endpoint</th>
                <th class="py-1.5 pr-3">Handshake</th>
                <th class="py-1.5 pr-3">↓ RX (Up từ client)</th>
                <th class="py-1.5 pr-3">↑ TX (Down về client)</th>
                <th class="py-1.5 text-right">Thao tác</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="peer in iface.peers" :key="peer.public_key" class="border-b border-white/5">
                <td class="py-2 pr-3">
                  <div class="flex items-center gap-1.5 font-semibold">
                    <span class="w-2 h-2 rounded-full" :class="peer.online ? 'bg-emerald-400' : 'bg-gray-500'"></span>
                    <span>{{ peer.name }}</span>
                  </div>
                  <div class="text-[10px] text-gray-500 mono">{{ peer.public_key.slice(0, 16) }}…</div>
                </td>
                <td class="py-2 pr-3 mono text-sky-300">{{ peer.allowed_ips }}</td>
                <td class="py-2 pr-3 mono text-gray-300">{{ peer.endpoint || '—' }}</td>
                <td class="py-2 pr-3" :class="peer.online ? 'text-emerald-300' : 'text-gray-400'">{{ formatHandshake(peer.latest_handshake) }}</td>
                <td class="py-2 pr-3 mono text-emerald-300">{{ formatBytes(peer.rx_bytes) }}</td>
                <td class="py-2 pr-3 mono text-amber-300">{{ formatBytes(peer.tx_bytes) }}</td>
                <td class="py-2 text-right">
                  <button type="button" class="text-rose-400 hover:text-rose-300 text-[11px] px-2 py-0.5 rounded border border-rose-500/30" @click="deleteWireGuardPeer(iface.name, peer)">
                    Xóa
                  </button>
                </td>
              </tr>
              <tr v-if="!iface.peers?.length">
                <td colspan="7" class="py-3 text-center text-gray-400">Chưa có client nào được cấu hình trên {{ iface.name }}.</td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- Add WireGuard Client -->
        <form class="flex flex-wrap items-center gap-2 pt-2 border-t border-white/10" @submit.prevent="addWireGuardPeer(iface.name)">
          <input v-model="newPeerName" type="text" class="pro-input text-xs flex-1 min-w-[180px]" placeholder="Tên thiết bị mới (VD: iPhone, Laptop)..." />
          <button type="submit" class="btn-primary text-xs py-1.5 px-3" :disabled="addingPeer">
            {{ addingPeer ? 'Đang tạo…' : '➕ Thêm Client &amp; Tạo .conf' }}
          </button>
        </form>
      </div>

      <!-- Newly generated .conf box -->
      <div v-if="generatedConf" class="rounded-xl border border-emerald-500/30 bg-emerald-950/20 p-3 space-y-2 text-xs">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-bold text-emerald-300">📄 Cấu hình mới cho "{{ generatedConf.name }}" ({{ generatedConf.allowed_ips }})</span>
          <div class="flex items-center gap-2">
            <button type="button" class="btn-secondary text-[11px] py-1 px-2" @click="copyConf">📋 Copy .conf</button>
            <button type="button" class="btn-primary text-[11px] py-1 px-2" @click="downloadConf">💾 Tải file .conf</button>
            <button type="button" class="text-gray-400 hover:text-white px-1" @click="generatedConf = null">✕</button>
          </div>
        </div>
        <div class="flex flex-col md:flex-row gap-3 items-start">
          <div v-if="generatedConf.qr_data_url" class="shrink-0 p-2 rounded-lg bg-white text-center space-y-1">
            <img :src="generatedConf.qr_data_url" :alt="`WireGuard QR ${generatedConf.name}`" class="w-44 h-44 object-contain" />
            <div class="text-[10px] font-bold text-gray-800">📱 Quét bằng WireGuard iOS / Android</div>
          </div>
          <pre class="flex-1 w-full p-2.5 rounded bg-black/50 text-[11px] mono text-gray-200 overflow-x-auto">{{ generatedConf.config }}</pre>
        </div>
      </div>
    </div>

    <!-- Cloudflare Tunnel Monitor (auto-shown when installed) -->
    <div v-if="data?.cloudflared?.installed" class="rounded-xl border p-3 space-y-2 text-xs" style="background: var(--bg-surface); border-color: var(--border-subtle)">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span class="font-bold">☁️ Cloudflare Tunnel (`cloudflared`)</span>
        <span class="badge" :class="data.cloudflared.running ? 'badge-green' : 'badge-amber'">
          {{ data.cloudflared.running ? 'ĐANG CHẠY' : 'ĐANG DỪNG' }}
        </span>
      </div>
      <div class="text-[11px] text-gray-400 space-y-0.5 mono">
        <div v-if="data.cloudflared.tunnel_id">Tunnel ID: {{ data.cloudflared.tunnel_id }}</div>
        <div v-if="data.cloudflared.config_path">Config: {{ data.cloudflared.config_path }}</div>
      </div>
      <div v-if="data.cloudflared.ingress?.length" class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead>
            <tr class="border-b border-white/10 text-[10px] uppercase text-gray-400">
              <th class="py-1 pr-3">Public Hostname</th>
              <th class="py-1">Local Service</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, idx) in data.cloudflared.ingress" :key="idx" class="border-b border-white/5 mono">
              <td class="py-1.5 pr-3 text-sky-300">{{ r.hostname || '(catch-all)' }}</td>
              <td class="py-1.5 text-gray-300">{{ r.service }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Tailscale Monitor (auto-shown when installed) -->
    <div v-if="data?.tailscale?.installed" class="rounded-xl border p-3 space-y-2 text-xs" style="background: var(--bg-surface); border-color: var(--border-subtle)">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <span class="font-bold">🕸️ Tailscale Mesh</span>
          <span class="badge" :class="data.tailscale.running ? 'badge-green' : 'badge-amber'">{{ data.tailscale.backend_state || (data.tailscale.running ? 'Running' : 'Stopped') }}</span>
          <span v-if="data.tailscale.self_ips?.length" class="mono text-sky-300">{{ data.tailscale.self_ips.join(', ') }}</span>
        </div>
        <div class="flex items-center gap-3 mono">
          <span class="text-emerald-300">↓ RX: {{ formatBytes(data.tailscale.total_rx_bytes) }}</span>
          <span class="text-amber-300">↑ TX: {{ formatBytes(data.tailscale.total_tx_bytes) }}</span>
        </div>
      </div>
      <div v-if="data.tailscale.peers?.length" class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead>
            <tr class="border-b border-white/10 text-[10px] uppercase text-gray-400">
              <th class="py-1 pr-3">Thiết bị</th>
              <th class="py-1 pr-3">OS</th>
              <th class="py-1 pr-3">Tailscale IP</th>
              <th class="py-1 pr-3">Kết nối</th>
              <th class="py-1 pr-3">↓ RX</th>
              <th class="py-1">↑ TX</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="tp in data.tailscale.peers" :key="tp.dns_name || tp.hostname" class="border-b border-white/5">
              <td class="py-1.5 pr-3 font-semibold">
                <span class="inline-block w-2 h-2 rounded-full mr-1.5" :class="tp.online ? 'bg-emerald-400' : 'bg-gray-500'"></span>
                {{ tp.hostname }}
              </td>
              <td class="py-1.5 pr-3 text-gray-400">{{ tp.os || '—' }}</td>
              <td class="py-1.5 pr-3 mono text-sky-300">{{ tp.ips?.join(', ') }}</td>
              <td class="py-1.5 pr-3 mono text-gray-300">{{ tp.cur_addr ? `Direct (${tp.cur_addr})` : (tp.relay ? `DERP (${tp.relay})` : '—') }}</td>
              <td class="py-1.5 pr-3 mono text-emerald-300">{{ formatBytes(tp.rx_bytes) }}</td>
              <td class="py-1.5 mono text-amber-300">{{ formatBytes(tp.tx_bytes) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
