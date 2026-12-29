<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { apiRequest } from '@/services/api'

interface WgPeer {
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

interface WgIface {
  name: string
  up: boolean
  public_key: string
  listen_port: number
  addresses: string[]
  total_rx_bytes: number
  total_tx_bytes: number
  peers: WgPeer[]
}

interface TunnelsData {
  timestamp: number
  wireguard: {
    installed: boolean
    interfaces: WgIface[]
  }
  cloudflared: {
    installed: boolean
    running: boolean
    version: string
    tunnel_id: string
    ingress: { hostname: string; service: string }[]
  }
  tailscale: {
    installed: boolean
    running: boolean
    backend_state: string
    hostname: string
    self_ips: string[]
    total_rx_bytes: number
    total_tx_bytes: number
    peers: { hostname: string; os: string; ips: string[]; online: boolean; cur_addr: string; relay: string; rx_bytes: number; tx_bytes: number }[]
  }
}

const data = ref<TunnelsData | null>(null)
const activeTab = ref<'wireguard' | 'cloudflared' | 'tailscale'>('wireguard')
const rxRate = ref(0)
const txRate = ref(0)
const history = ref<{ rx: number; tx: number }[]>([])
const toggling = ref(false)

let prevBytes: { ts: number; rx: number; tx: number } | null = null
let timer: ReturnType<typeof setInterval> | null = null

function fmtBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = bytes
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`
}

function fmtRate(bps: number): string {
  if (!bps || bps < 1) return '0 B/s'
  return `${fmtBytes(bps)}/s`
}

function fmtHandshake(unixSec: number): string {
  if (!unixSec || unixSec <= 0) return 'Chưa bắt tay'
  const now = data.value?.timestamp || Math.floor(Date.now() / 1000)
  const diff = Math.max(0, now - unixSec)
  if (diff < 60) return `${diff}s trước`
  if (diff < 3600) return `${Math.floor(diff / 60)}p trước`
  if (diff < 86400) return `${Math.floor(diff / 3600)}h trước`
  return `${Math.floor(diff / 86400)}d trước`
}

const anyActive = computed(() => {
  if (!data.value) return false
  return Boolean(
    data.value.wireguard?.interfaces?.some((i) => i.up) ||
      data.value.cloudflared?.running ||
      data.value.tailscale?.running,
  )
})

const anyInstalled = computed(() => {
  if (!data.value) return false
  return Boolean(
    data.value.wireguard?.installed ||
      data.value.cloudflared?.installed ||
      data.value.tailscale?.installed,
  )
})

const totalTraffic = computed(() => {
  if (!data.value) return { rx: 0, tx: 0 }
  const wgRx = (data.value.wireguard?.interfaces || []).reduce((s, i) => s + (i.total_rx_bytes || 0), 0)
  const wgTx = (data.value.wireguard?.interfaces || []).reduce((s, i) => s + (i.total_tx_bytes || 0), 0)
  const tsRx = data.value.tailscale?.total_rx_bytes || 0
  const tsTx = data.value.tailscale?.total_tx_bytes || 0
  return { rx: wgRx + tsRx, tx: wgTx + tsTx }
})

const maxHistoryRate = computed(() => {
  let m = 1024
  for (const h of history.value) {
    if (h.rx > m) m = h.rx
    if (h.tx > m) m = h.tx
  }
  return m
})

async function fetchTunnels() {
  try {
    const res = await apiRequest<TunnelsData>('/access/tunnels')
    data.value = res

    // Auto-select first installed engine if current tab is not installed
    if (
      (activeTab.value === 'wireguard' && !res.wireguard?.installed) ||
      (activeTab.value === 'cloudflared' && !res.cloudflared?.installed) ||
      (activeTab.value === 'tailscale' && !res.tailscale?.installed)
    ) {
      if (res.wireguard?.installed) activeTab.value = 'wireguard'
      else if (res.cloudflared?.installed) activeTab.value = 'cloudflared'
      else if (res.tailscale?.installed) activeTab.value = 'tailscale'
    }

    const nowMs = Date.now()
    const curRx =
      (res.wireguard?.interfaces || []).reduce((s, i) => s + (i.total_rx_bytes || 0), 0) +
      (res.tailscale?.total_rx_bytes || 0)
    const curTx =
      (res.wireguard?.interfaces || []).reduce((s, i) => s + (i.total_tx_bytes || 0), 0) +
      (res.tailscale?.total_tx_bytes || 0)

    if (prevBytes) {
      const dt = Math.max(0.5, (nowMs - prevBytes.ts) / 1000)
      const drx = Math.max(0, (curRx - prevBytes.rx) / dt)
      const dtx = Math.max(0, (curTx - prevBytes.tx) / dt)
      rxRate.value = drx
      txRate.value = dtx
      history.value = [...history.value.slice(-17), { rx: drx, tx: dtx }]
    }
    prevBytes = { ts: nowMs, rx: curRx, tx: curTx }
  } catch {
    // keep last known state
  }
}

async function toggleWg(iface: WgIface) {
  toggling.value = true
  try {
    await apiRequest('/access/tunnels/wireguard/toggle', {
      method: 'POST',
      body: JSON.stringify({ interface: iface.name, action: iface.up ? 'down' : 'up' }),
    })
    await fetchTunnels()
  } finally {
    toggling.value = false
  }
}

onMounted(() => {
  fetchTunnels()
  timer = setInterval(fetchTunnels, 3000)
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="surface-panel p-2.5 flex flex-col justify-between">
    <div class="flex items-center justify-between pb-1.5 mb-1.5 border-b border-white/10">
      <span class="font-bold text-gray-200 text-xs uppercase tracking-wider flex items-center gap-1.5">
        <span class="w-2 h-2 rounded-full" :class="anyActive ? 'bg-emerald-400 animate-pulse' : (anyInstalled ? 'bg-amber-400' : 'bg-gray-500')"></span>
        Giám Sát VPN (Tự Nhận Diện)
      </span>
      <RouterLink to="/access" class="text-[11px] text-sky-400 hover:underline font-semibold">Quản lý &amp; Thêm Client →</RouterLink>
    </div>

    <div class="overflow-auto h-48 space-y-2 text-[11px]">
      <!-- Engine Selector Tabs + Live Rate -->
      <div v-if="data" class="flex flex-wrap items-center justify-between gap-1.5">
        <div class="flex items-center gap-1">
          <button
            type="button"
            class="px-2 py-0.5 rounded text-[10px] font-bold border transition cursor-pointer"
            :class="activeTab === 'wireguard' ? 'bg-emerald-500/20 border-emerald-400/50 text-emerald-300' : 'bg-white/5 border-white/10 text-gray-400 hover:text-gray-200'"
            @click="activeTab = 'wireguard'"
          >
            WG {{ data.wireguard?.interfaces?.some(i => i.up) ? '●' : (data.wireguard?.installed ? '○' : '—') }}
          </button>
          <button
            type="button"
            class="px-2 py-0.5 rounded text-[10px] font-bold border transition cursor-pointer"
            :class="activeTab === 'cloudflared' ? 'bg-sky-500/20 border-sky-400/50 text-sky-300' : 'bg-white/5 border-white/10 text-gray-400 hover:text-gray-200'"
            @click="activeTab = 'cloudflared'"
          >
            CF {{ data.cloudflared?.running ? '●' : (data.cloudflared?.installed ? '○' : '—') }}
          </button>
          <button
            type="button"
            class="px-2 py-0.5 rounded text-[10px] font-bold border transition cursor-pointer"
            :class="activeTab === 'tailscale' ? 'bg-violet-500/20 border-violet-400/50 text-violet-300' : 'bg-white/5 border-white/10 text-gray-400 hover:text-gray-200'"
            @click="activeTab = 'tailscale'"
          >
            TS {{ data.tailscale?.running ? '●' : (data.tailscale?.installed ? '○' : '—') }}
          </button>
        </div>

        <div class="flex items-center gap-2 mono text-[10.5px]">
          <span class="text-emerald-300" title="Tốc độ nhận hiện tại">↓ {{ fmtRate(rxRate) }}</span>
          <span class="text-amber-300" title="Tốc độ gửi hiện tại">↑ {{ fmtRate(txRate) }}</span>
        </div>
      </div>

      <!-- Mini Live Traffic Sparkline -->
      <div v-if="anyActive" class="rounded border border-white/10 bg-black/30 px-2 py-1 flex items-end justify-between gap-2">
        <div class="flex items-end gap-[2px] h-5 flex-1">
          <div
            v-for="(pt, idx) in history"
            :key="idx"
            class="flex-1 flex flex-col justify-end gap-[1px] h-full"
          >
            <div class="w-full bg-amber-400/80 rounded-t-[1px]" :style="{ height: `${Math.max(10, Math.round((pt.tx / maxHistoryRate) * 100))}%` }"></div>
            <div class="w-full bg-emerald-400/80 rounded-b-[1px]" :style="{ height: `${Math.max(10, Math.round((pt.rx / maxHistoryRate) * 100))}%` }"></div>
          </div>
          <div v-if="!history.length" class="text-[10px] text-gray-500 self-center">Đang đo lưu lượng…</div>
        </div>
        <div class="text-[10px] mono text-gray-400 shrink-0 text-right">
          Tổng: <span class="text-emerald-300">↓{{ fmtBytes(totalTraffic.rx) }}</span> · <span class="text-amber-300">↑{{ fmtBytes(totalTraffic.tx) }}</span>
        </div>
      </div>

      <!-- Tab: WireGuard -->
      <template v-if="activeTab === 'wireguard'">
        <template v-if="data?.wireguard?.installed">
          <div v-for="iface in data.wireguard.interfaces" :key="iface.name" class="rounded border border-white/10 bg-black/25 p-2 space-y-1.5">
            <div class="flex items-center justify-between gap-2 mono">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="font-bold text-gray-100">{{ iface.name }}</span>
                <span class="text-sky-300 text-[10.5px]">{{ iface.addresses?.[0] || '10.0.0.1/24' }}</span>
                <span class="text-gray-500 text-[10px]">UDP/{{ iface.listen_port || 51820 }}</span>
              </div>
              <button
                type="button"
                class="px-2 py-0.5 rounded text-[10px] font-bold border transition cursor-pointer"
                :class="iface.up ? 'bg-emerald-500/20 border-emerald-500/40 text-emerald-300 hover:bg-rose-500/20 hover:border-rose-500/40 hover:text-rose-300' : 'bg-gray-500/20 border-gray-500/40 text-gray-300 hover:bg-emerald-500/20 hover:text-emerald-300'"
                :disabled="toggling"
                @click="toggleWg(iface)"
              >
                {{ iface.up ? '● UP' : '○ DOWN' }}
              </button>
            </div>

            <div v-for="p in iface.peers" :key="p.public_key" class="rounded bg-white/[0.03] px-2 py-1.5 space-y-1 border border-white/5">
              <div class="flex items-center justify-between gap-2 mono">
                <span class="font-semibold text-gray-200 truncate">
                  <span class="inline-block w-1.5 h-1.5 rounded-full mr-1" :class="p.online ? 'bg-emerald-400' : 'bg-gray-500'"></span>
                  {{ p.name }} <span class="text-sky-300 font-normal">{{ p.allowed_ips.replace('/32', '') }}</span>
                </span>
                <span class="text-[10px] shrink-0" :class="p.online ? 'text-emerald-300' : 'text-gray-500'">
                  {{ fmtHandshake(p.latest_handshake) }}
                </span>
              </div>
              <div class="flex items-center justify-between gap-2 text-[10px] mono text-gray-400">
                <span class="truncate">{{ p.endpoint || 'Chờ kết nối…' }}</span>
                <span class="shrink-0">
                  <span class="text-emerald-300">↓{{ fmtBytes(p.rx_bytes) }}</span> ·
                  <span class="text-amber-300">↑{{ fmtBytes(p.tx_bytes) }}</span>
                </span>
              </div>
            </div>

            <div v-if="!iface.peers?.length" class="text-[10.5px] text-gray-500 text-center py-1">
              Chưa có client — bấm "Quản lý &amp; Thêm Client →" để tạo .conf
            </div>
          </div>
        </template>
        <div v-else class="text-center text-gray-500 py-5 text-xs">
          WireGuard chưa cài. Cài <code>wireguard-tools</code> tại <RouterLink to="/apps" class="text-sky-400 underline">Ứng dụng</RouterLink>.
        </div>
      </template>

      <!-- Tab: Cloudflare Tunnel -->
      <template v-else-if="activeTab === 'cloudflared'">
        <div v-if="data?.cloudflared?.installed" class="rounded border border-white/10 bg-black/25 p-2 space-y-1 mono text-[10.5px]">
          <div class="flex items-center justify-between">
            <span class="font-bold text-gray-200">☁️ {{ data.cloudflared.version || 'cloudflared' }}</span>
            <span class="badge text-[9.5px]" :class="data.cloudflared.running ? 'badge-green' : 'badge-amber'">{{ data.cloudflared.running ? 'RUNNING' : 'STOPPED' }}</span>
          </div>
          <div v-if="data.cloudflared.tunnel_id" class="text-gray-400 truncate">Tunnel: {{ data.cloudflared.tunnel_id }}</div>
          <div v-for="(r, i) in data.cloudflared.ingress" :key="i" class="flex justify-between gap-2 border-t border-white/5 pt-1">
            <span class="text-sky-300 truncate">{{ r.hostname || '(catch-all)' }}</span>
            <span class="text-gray-400 shrink-0">{{ r.service }}</span>
          </div>
        </div>
        <div v-else class="text-center text-gray-500 py-5 text-xs">
          Cloudflare Tunnel chưa cài. Khi cài <code>cloudflared</code> từ <RouterLink to="/apps" class="text-sky-400 underline">Ứng dụng</RouterLink>, card sẽ tự động nhận diện.
        </div>
      </template>

      <!-- Tab: Tailscale -->
      <template v-else-if="activeTab === 'tailscale'">
        <div v-if="data?.tailscale?.installed" class="rounded border border-white/10 bg-black/25 p-2 space-y-1 mono text-[10.5px]">
          <div class="flex items-center justify-between">
            <span class="font-bold text-gray-200">🕸️ {{ data.tailscale.hostname || 'Tailscale' }} <span class="text-sky-300 font-normal">{{ data.tailscale.self_ips?.[0] || '' }}</span></span>
            <span class="badge text-[9.5px]" :class="data.tailscale.running ? 'badge-green' : 'badge-amber'">{{ data.tailscale.backend_state || (data.tailscale.running ? 'Running' : 'Stopped') }}</span>
          </div>
          <div v-for="tp in data.tailscale.peers" :key="tp.hostname" class="flex items-center justify-between gap-2 border-t border-white/5 pt-1">
            <span class="truncate text-gray-300">{{ tp.online ? '🟢' : '⚪' }} {{ tp.hostname }} <span class="text-sky-300">{{ tp.ips?.[0] || '' }}</span></span>
            <span class="shrink-0 text-gray-400">↓{{ fmtBytes(tp.rx_bytes) }} ↑{{ fmtBytes(tp.tx_bytes) }}</span>
          </div>
        </div>
        <div v-else class="text-center text-gray-500 py-5 text-xs">
          Tailscale chưa cài. Khi cài <code>tailscale</code> từ <RouterLink to="/apps" class="text-sky-400 underline">Ứng dụng</RouterLink>, card sẽ tự động nhận diện.
        </div>
      </template>
    </div>
  </div>
</template>
