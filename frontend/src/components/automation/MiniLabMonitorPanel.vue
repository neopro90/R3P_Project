<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiRequest } from '@/services/api'
import { confirmAction } from '@/composables/useConfirm'

interface UBIHealth {
  available: boolean
  status: string
  bad_peb_count: number
  max_erase_count: number
  avail_eraseblocks: number
  total_eraseblocks: number
  reserved_for_bad: number
}

interface MiniLabDiag {
  lan_ip: string
  dhcp_lan_ignored: boolean
  dhcp_conflict_detected: boolean
  wifi_radios_off: boolean
  adblock_enabled: boolean
  adblock_rules: number
  usb_standby_enabled: boolean
  usb_standby_minutes: number
  dns_setup_hint: string
}

interface MonitorTarget {
  id: string
  name: string
  type: 'tcp' | 'http'
  address: string
  enabled: boolean
  status: string
  latency_ms: number
  last_checked?: string
  last_error?: string
  consecutive_fails?: number
}

interface MonitorConfig {
  enabled: boolean
  interval_sec: number
  cooldown_min: number
  alert_telegram: boolean
  digest_enabled: boolean
  digest_hour: number
  targets: MonitorTarget[]
}

const ubi = ref<UBIHealth>({ available: false, status: 'unavailable', bad_peb_count: 0, max_erase_count: 0, avail_eraseblocks: 0, total_eraseblocks: 0, reserved_for_bad: 0 })
const diag = ref<MiniLabDiag>({
  lan_ip: '192.168.1.7',
  dhcp_lan_ignored: false,
  dhcp_conflict_detected: false,
  wifi_radios_off: true,
  adblock_enabled: false,
  adblock_rules: 0,
  usb_standby_enabled: false,
  usb_standby_minutes: 20,
  dns_setup_hint: '',
})
const monitor = ref<MonitorConfig>({
  enabled: false,
  interval_sec: 300,
  cooldown_min: 30,
  alert_telegram: true,
  digest_enabled: false,
  digest_hour: 8,
  targets: [],
})

const newName = ref('')
const newType = ref<'tcp' | 'http'>('tcp')
const newAddr = ref('')
const standbyMins = ref(20)
const busy = ref(false)
const notice = ref('')
const errMsg = ref('')

async function loadLabStatus() {
  try {
    const res = await apiRequest<{ ubi_health: UBIHealth; diagnostics: MiniLabDiag; monitor: MonitorConfig }>('/lab/status')
    if (res?.ubi_health) ubi.value = res.ubi_health
    if (res?.diagnostics) {
      diag.value = res.diagnostics
      if (res.diagnostics.usb_standby_minutes > 0) standbyMins.value = res.diagnostics.usb_standby_minutes
    }
    if (res?.monitor) monitor.value = res.monitor
  } catch {
    // ignore on dev
  }
}

async function saveMonitor() {
  busy.value = true
  notice.value = ''
  errMsg.value = ''
  try {
    const res = await apiRequest<MonitorConfig>('/lab/monitor', {
      method: 'PUT',
      body: JSON.stringify(monitor.value),
    })
    if (res) monitor.value = res
    notice.value = 'Đã lưu cấu hình Giám sát Uptime & Báo cáo Telegram!'
    setTimeout(() => { notice.value = '' }, 3500)
  } catch (e) {
    errMsg.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

function addTarget() {
  const n = newName.value.trim()
  const a = newAddr.value.trim()
  if (!n || !a) return
  monitor.value.targets.push({
    id: `tgt_${Date.now().toString(36)}`,
    name: n,
    type: newType.value,
    address: a,
    enabled: true,
    status: 'pending',
    latency_ms: 0,
  })
  newName.value = ''
  newAddr.value = ''
  void saveMonitor()
}

function removeTarget(idx: number) {
  monitor.value.targets.splice(idx, 1)
  void saveMonitor()
}

async function runAction(action: string, extra?: Record<string, unknown>) {
  if (action === 'disable_lan_dhcp') {
    const ok = await confirmAction({
      title: 'Tắt DHCP LAN trên R3P (Chế độ Mini Lab)',
      message: 'Tắt cấp phát DHCP trên cổng br-lan để tránh xung đột với modem chính, vẫn giữ nguyên AdBlock DNS Shield. Tiếp tục?',
      confirmLabel: 'Tắt DHCP LAN',
      danger: false,
    })
    if (!ok) return
  }
  busy.value = true
  notice.value = ''
  errMsg.value = ''
  try {
    const res = await apiRequest<{ message?: string; targets?: MonitorTarget[]; diagnostics?: MiniLabDiag }>('/lab/optimize', {
      method: 'POST',
      body: JSON.stringify({ action, ...extra }),
    })
    if (res?.targets) monitor.value.targets = res.targets
    if (res?.diagnostics) diag.value = res.diagnostics
    notice.value = res?.message || 'Hoàn tất!'
    setTimeout(() => { notice.value = '' }, 4000)
  } catch (e) {
    errMsg.value = (e as Error).message
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  void loadLabStatus()
})
</script>

<template>
  <div class="pro-card space-y-4">
    <div class="pro-card-header">
      <div class="flex flex-wrap items-center gap-2">
        <span class="pro-card-title">🧪 Trạm Mini Lab: Tối Ưu Hệ Thống, Sức Khỏe NAND UBI &amp; Giám Sát Uptime</span>
        <span v-if="ubi.available" class="badge text-[10px]" :class="ubi.status === 'healthy' ? 'badge-green' : 'badge-orange'">
          UBI NAND: {{ ubi.status.toUpperCase() }} (Bad PEB: {{ ubi.bad_peb_count }}, Max EC: {{ ubi.max_erase_count }})
        </span>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="btn-secondary text-xs py-1 px-2.5" :disabled="busy" @click="runAction('probe_now')">
          🔍 Kiểm tra ngay
        </button>
        <button type="button" class="btn-secondary text-xs py-1 px-2.5" :disabled="busy" @click="runAction('send_digest_now')">
          📨 Gửi báo cáo Telegram
        </button>
        <button type="button" class="btn-primary text-xs py-1 px-3" :disabled="busy" @click="saveMonitor">
          {{ busy ? 'Đang xử lý…' : 'Lưu Giám Sát' }}
        </button>
      </div>
    </div>

    <div v-if="notice" class="p-2.5 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-emerald-300 text-xs">
      ✅ {{ notice }}
    </div>
    <div v-if="errMsg" class="p-2.5 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-300 text-xs">
      ⚠️ {{ errMsg }}
    </div>

    <!-- Row 1: Mini Lab Appliance Diagnostics & 1-Click Optimization -->
    <div class="grid grid-cols-1 md:grid-cols-3 gap-2.5 text-xs">
      <div class="rounded-xl border p-3 flex flex-col justify-between gap-2" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div class="flex items-center justify-between gap-2">
          <span class="font-bold">🔌 DHCP LAN (Non-Gateway)</span>
          <span class="badge text-[10px]" :class="diag.dhcp_lan_ignored ? 'badge-green' : 'badge-orange'">
            {{ diag.dhcp_lan_ignored ? 'Đã tắt gọn' : (diag.dhcp_conflict_detected ? 'Xung đột DHCP!' : 'Đang bật') }}
          </span>
        </div>
        <p class="text-[11px]" style="color: var(--text-muted)">
          Nếu modem chính đã cấp IP, nên tắt DHCP trên R3P và chỉ giữ AdBlock DNS để log sạch &amp; tránh trùng IP.
        </p>
        <button
          v-if="!diag.dhcp_lan_ignored"
          type="button"
          class="btn-secondary text-[11px] py-1 px-2.5 self-start"
          :disabled="busy"
          @click="runAction('disable_lan_dhcp')"
        >
          ⚡ Tắt DHCP LAN (Giữ DNS)
        </button>
      </div>

      <div class="rounded-xl border p-3 flex flex-col justify-between gap-2" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div class="flex items-center justify-between gap-2">
          <span class="font-bold">💤 Tự nghỉ ổ USB 3.0</span>
          <span class="badge text-[10px]" :class="diag.usb_standby_enabled ? 'badge-green' : 'badge-gray'">
            {{ diag.usb_standby_enabled ? `${diag.usb_standby_minutes} phút` : 'Đang tắt' }}
          </span>
        </div>
        <div class="flex items-center gap-2">
          <select v-model.number="standbyMins" class="pro-input text-xs py-1">
            <option :value="10">10 phút</option>
            <option :value="15">15 phút</option>
            <option :value="20">20 phút (Khuyên dùng)</option>
            <option :value="30">30 phút</option>
            <option :value="0">Tắt tự nghỉ</option>
          </select>
          <button type="button" class="btn-secondary text-[11px] py-1 px-2.5" :disabled="busy" @click="runAction('set_usb_standby', { minutes: standbyMins })">
            Áp dụng
          </button>
        </div>
      </div>

      <div class="rounded-xl border p-3 flex flex-col justify-between gap-2" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div class="flex items-center justify-between gap-2">
          <span class="font-bold">🛡️ AdBlock DNS &amp; Wi-Fi</span>
          <span class="badge text-[10px]" :class="diag.adblock_enabled ? 'badge-green' : 'badge-gray'">
            {{ diag.adblock_enabled ? `${diag.adblock_rules.toLocaleString()} quy tắc` : 'DNS thường' }}
          </span>
        </div>
        <p class="text-[11px]" style="color: var(--text-muted)">
          {{ diag.dns_setup_hint }} Wi-Fi: <b>{{ diag.wifi_radios_off ? 'Đang tắt (mát máy)' : 'Đang phát' }}</b>.
        </p>
      </div>
    </div>

    <!-- Row 2: Uptime Monitor & Daily Digest Controls -->
    <div class="rounded-xl border p-3 space-y-3" style="background: var(--bg-surface); border-color: var(--border-subtle)">
      <div class="flex flex-wrap items-center gap-4 text-xs">
        <label class="flex items-center gap-2 font-semibold cursor-pointer">
          <input v-model="monitor.enabled" type="checkbox" class="rounded accent-emerald-500" />
          <span>Bật giám sát Uptime định kỳ</span>
        </label>
        <label class="flex items-center gap-2 font-semibold cursor-pointer">
          <input v-model="monitor.alert_telegram" type="checkbox" class="rounded accent-sky-500" />
          <span>Cảnh báo Telegram (2 lần lỗi mới báo · cooldown {{ monitor.cooldown_min }}p)</span>
        </label>
        <label class="flex items-center gap-2 font-semibold cursor-pointer">
          <input v-model="monitor.digest_enabled" type="checkbox" class="rounded accent-violet-500" />
          <span>Gửi báo cáo sức khỏe mỗi ngày lúc</span>
          <input v-model.number="monitor.digest_hour" type="number" min="0" max="23" class="pro-input w-14 py-0.5 text-center mono text-xs" />
          <span>giờ</span>
        </label>
      </div>

      <!-- Target List -->
      <div class="space-y-1.5">
        <div
          v-for="(t, idx) in monitor.targets"
          :key="t.id"
          class="flex flex-wrap items-center justify-between gap-2 px-2.5 py-2 rounded-lg border text-xs"
          style="border-color: var(--border-subtle)"
        >
          <div class="flex items-center gap-2 min-w-0">
            <input v-model="t.enabled" type="checkbox" class="rounded accent-emerald-500" />
            <span class="badge text-[10px]" :class="t.status === 'up' ? 'badge-green' : (t.status === 'down' ? 'badge-orange' : 'badge-gray')">
              {{ t.status.toUpperCase() }}
            </span>
            <span class="font-semibold truncate">{{ t.name }}</span>
            <code class="mono text-[11px] opacity-75 truncate">{{ t.type }}://{{ t.address }}</code>
          </div>
          <div class="flex items-center gap-2 shrink-0 mono text-[11px]">
            <span v-if="t.latency_ms > 0">{{ t.latency_ms }}ms</span>
            <span v-if="t.last_error" class="text-rose-400 max-w-[180px] truncate" :title="t.last_error">{{ t.last_error }}</span>
            <button type="button" class="btn-secondary text-[10.5px] py-0.5 px-2 text-rose-400" @click="removeTarget(idx)">Xóa</button>
          </div>
        </div>
      </div>

      <!-- Add Target Form -->
      <div class="grid grid-cols-1 sm:grid-cols-12 gap-2 pt-2 border-t" style="border-color: var(--border-subtle)">
        <input v-model="newName" type="text" class="sm:col-span-4 pro-input text-xs" placeholder="Tên (vd: PC chính, Camera, Web...)" />
        <select v-model="newType" class="sm:col-span-2 pro-input text-xs">
          <option value="tcp">TCP (host:port)</option>
          <option value="http">HTTP/HTTPS URL</option>
        </select>
        <input v-model="newAddr" type="text" class="sm:col-span-4 pro-input mono text-xs" :placeholder="newType === 'tcp' ? '192.168.1.1:80' : 'https://example.com'" />
        <button type="button" class="sm:col-span-2 btn-secondary text-xs py-1" @click="addTarget">+ Thêm mục tiêu</button>
      </div>
    </div>
  </div>
</template>
