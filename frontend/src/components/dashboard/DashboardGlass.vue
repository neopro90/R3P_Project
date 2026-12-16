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

const glassTab = ref<'clients' | 'logs'>('clients')
</script>

<template>
  <div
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
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="clearActionNotice">✕</button>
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
</template>
