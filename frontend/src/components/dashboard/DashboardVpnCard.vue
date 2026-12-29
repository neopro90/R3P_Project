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
  rx_bytes: number
  tx_bytes: number
  online: boolean
}

interface WgIface {
  name: string
  up: boolean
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
    tunnel_id: string
    ingress: { hostname: string; service: string }[]
  }
  tailscale: {
    installed: boolean
    running: boolean
    backend_state: string
    self_ips: string[]
    total_rx_bytes: number
    total_tx_bytes: number
    peers: { hostname: string; ips: string[]; online: boolean; rx_bytes: number; tx_bytes: number }[]
  }
}

const data = ref<TunnelsData | null>(null)
let timer: ReturnType<typeof setInterval> | null = null

function fmtBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const u = ['B', 'KB', 'MB', 'GB']
  let i = 0
  let v = bytes
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`
}

function fmtHandshake(unixSec: number): string {
  if (!unixSec || unixSec <= 0) return 'Chưa kết nối'
  const now = data.value?.timestamp || Math.floor(Date.now() / 1000)
  const diff = Math.max(0, now - unixSec)
  if (diff < 60) return `${diff}s`
  if (diff < 3600) return `${Math.floor(diff / 60)}m`
  if (diff < 86400) return `${Math.floor(diff / 3600)}h`
  return `${Math.floor(diff / 86400)}d`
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

async function fetchTunnels() {
  try {
    data.value = await apiRequest<TunnelsData>('/access/tunnels')
  } catch {
    // Keep last known snapshot
  }
}

onMounted(() => {
  fetchTunnels()
  timer = setInterval(fetchTunnels, 5000)
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="surface-panel p-2.5 flex flex-col justify-between">
    <div class="flex items-center justify-between pb-1.5 mb-1.5 border-b border-white/10">
      <span class="font-bold text-gray-200 text-xs uppercase tracking-wider flex items-center gap-1.5">
        <span class="w-2 h-2 rounded-full" :class="anyActive ? 'bg-emerald-400' : (anyInstalled ? 'bg-amber-400' : 'bg-gray-500')"></span>
        Giám Sát VPN (Tự Nhận Diện)
      </span>
      <RouterLink to="/access" class="text-[11px] text-sky-400 hover:underline font-semibold">Quản lý VPN →</RouterLink>
    </div>

    <div class="overflow-auto h-48 space-y-2 text-[11.5px]">
      <!-- Compact Auto-Detection Status Strip -->
      <div v-if="data" class="flex flex-wrap gap-1.5 text-[10px]">
        <span class="badge" :class="data.wireguard?.interfaces?.some(i => i.up) ? 'badge-green' : (data.wireguard?.installed ? 'badge-amber' : 'badge-gray')">
          WG: {{ data.wireguard?.interfaces?.some(i => i.up) ? 'ON' : (data.wireguard?.installed ? 'OFF' : '—') }}
        </span>
        <span class="badge" :class="data.cloudflared?.running ? 'badge-green' : (data.cloudflared?.installed ? 'badge-amber' : 'badge-gray')">
          CF: {{ data.cloudflared?.running ? 'ON' : (data.cloudflared?.installed ? 'OFF' : '—') }}
        </span>
        <span class="badge" :class="data.tailscale?.running ? 'badge-green' : (data.tailscale?.installed ? 'badge-amber' : 'badge-gray')">
          TS: {{ data.tailscale?.running ? 'ON' : (data.tailscale?.installed ? 'OFF' : '—') }}
        </span>
      </div>

      <!-- WireGuard Interfaces & Peers -->
      <template v-if="data?.wireguard?.installed">
        <div v-for="iface in data.wireguard.interfaces" :key="iface.name" class="rounded border border-white/10 bg-black/20 p-1.5 space-y-1">
          <div class="flex items-center justify-between mono text-[11px]">
            <span class="font-bold text-gray-200">{{ iface.name }} <span class="text-gray-400 font-normal">UDP/{{ iface.listen_port || 51820 }}</span></span>
            <span class="flex items-center gap-2">
              <span class="text-emerald-300">↓{{ fmtBytes(iface.total_rx_bytes) }}</span>
              <span class="text-amber-300">↑{{ fmtBytes(iface.total_tx_bytes) }}</span>
              <span class="badge text-[9.5px]" :class="iface.up ? 'badge-green' : 'badge-gray'">{{ iface.up ? 'UP' : 'DOWN' }}</span>
            </span>
          </div>
          <div v-for="p in iface.peers" :key="p.public_key" class="flex items-center justify-between gap-1 text-[10.5px] mono border-t border-white/5 pt-1">
            <span class="truncate text-gray-300">
              <span class="inline-block w-1.5 h-1.5 rounded-full mr-1" :class="p.online ? 'bg-emerald-400' : 'bg-gray-500'"></span>
              {{ p.name }} <span class="text-sky-300">{{ p.allowed_ips.replace('/32', '') }}</span>
            </span>
            <span class="shrink-0 text-gray-400">
              {{ fmtHandshake(p.latest_handshake) }} · <span class="text-emerald-300">↓{{ fmtBytes(p.rx_bytes) }}</span> <span class="text-amber-300">↑{{ fmtBytes(p.tx_bytes) }}</span>
            </span>
          </div>
          <div v-if="!iface.peers?.length" class="text-[10.5px] text-gray-500">Chưa có peer nào</div>
        </div>
      </template>

      <!-- Cloudflare Tunnel -->
      <div v-if="data?.cloudflared?.installed" class="rounded border border-white/10 bg-black/20 p-1.5 space-y-0.5 mono text-[10.5px]">
        <div class="flex items-center justify-between">
          <span class="font-bold text-gray-200">☁️ Cloudflared</span>
          <span class="badge text-[9.5px]" :class="data.cloudflared.running ? 'badge-green' : 'badge-amber'">{{ data.cloudflared.running ? 'RUNNING' : 'STOPPED' }}</span>
        </div>
        <div v-for="(r, i) in (data.cloudflared.ingress || []).slice(0, 3)" :key="i" class="truncate text-gray-400">
          {{ r.hostname || '*' }} → {{ r.service }}
        </div>
      </div>

      <!-- Tailscale -->
      <div v-if="data?.tailscale?.installed" class="rounded border border-white/10 bg-black/20 p-1.5 space-y-0.5 mono text-[10.5px]">
        <div class="flex items-center justify-between">
          <span class="font-bold text-gray-200">🕸️ Tailscale <span class="text-sky-300 font-normal">{{ data.tailscale.self_ips?.[0] || '' }}</span></span>
          <span class="text-emerald-300">↓{{ fmtBytes(data.tailscale.total_rx_bytes) }} <span class="text-amber-300">↑{{ fmtBytes(data.tailscale.total_tx_bytes) }}</span></span>
        </div>
        <div v-for="tp in (data.tailscale.peers || []).slice(0, 3)" :key="tp.hostname" class="flex justify-between text-gray-400">
          <span class="truncate">{{ tp.online ? '🟢' : '⚪' }} {{ tp.hostname }}</span>
          <span>↓{{ fmtBytes(tp.rx_bytes) }} ↑{{ fmtBytes(tp.tx_bytes) }}</span>
        </div>
      </div>

      <div v-if="data && !anyInstalled" class="text-center text-gray-500 py-4 text-xs">
        Chưa cài plugin VPN nào. Cài WireGuard, Cloudflared hoặc Tailscale từ <RouterLink to="/apps" class="text-sky-400 underline">Ứng dụng</RouterLink>.
      </div>
    </div>
  </div>
</template>
