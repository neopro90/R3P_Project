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
  settingStandby,
  cpuTempItem,
  diskTempItem,
  loading,
  actionNotice,
  cpuHistory,
  ramHistory,
  rxHistory,
  txHistory,
  overlayPercentLabel,
  overlayBarWidth,
  overlayCapacityText,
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

const bigsurTab = ref<'clients' | 'services' | 'logs'>('clients')
</script>

<template>
  <div class="view-shell dashboard-bigsur h-full overflow-y-auto xl:overflow-hidden p-3 sm:p-4 flex flex-col gap-3">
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
</template>
