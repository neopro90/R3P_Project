<script setup lang="ts">
import { ref } from 'vue'
import type { DashboardData } from '@/composables/useDashboardData'

const props = defineProps<{ dashboard: DashboardData }>()

const {
  system,
  network,
  quickActions,
  services,
  radios,
  recentLogs,
  clearingLogs,
  adblockEnabled,
  adblockRules,
  dashboardError,
  glassGreeting,
  glassDateLabel,
  settingStandby,
  cpuTempItem,
  diskTempItem,
  loading,
  actionNotice,
  cpuHistory,
  ramHistory,
  rxHistory,
  txHistory,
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
  generatePoints,
  generateAreaPath,
  clearActionNotice,
  refreshDashboard,
  flushCache,
  clearLogs,
  triggerStandbyNow,
  quickServiceRestart,
} = props.dashboard

const liquidTab = ref<'clients' | 'logs'>('clients')
</script>

<template>
  <div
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
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="clearActionNotice">✕</button>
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
