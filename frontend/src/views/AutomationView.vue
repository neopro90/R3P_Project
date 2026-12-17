<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiRequest } from '@/services/api'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { confirmAction } from '@/composables/useConfirm'
import MiniLabMonitorPanel from '@/components/automation/MiniLabMonitorPanel.vue'

const { t } = useUiPreferences()

interface CronEntry {
  index: number
  schedule: string
  command: string
  description: string
  enabled: boolean
}

const jobs = ref<CronEntry[]>([])
const loading = ref(false)
const notice = ref<string | null>(null)
let noticeTimer: ReturnType<typeof setTimeout> | null = null
function showNotice(msg: string, ms = 4000) {
  notice.value = msg
  if (noticeTimer) clearTimeout(noticeTimer)
  noticeTimer = setTimeout(() => { notice.value = null }, ms)
}
const runOutput = ref<string | null>(null)
const runningCmd = ref<string | null>(null)

const showAddCron = ref(false)
const newCron = ref({
  schedule: '0 4 * * *',
  command: 'sync; echo 3 > /proc/sys/vm/drop_caches',
  description: 'Flush memory cache',
})

const telegramToken = ref('')
const telegramChatId = ref('')
const telegramEnabled = ref(true)
const telegramConfigured = ref(false)
const telegramMount = ref('')
const telegramPath = ref('')
const telegramTesting = ref(false)

async function loadAutomation() {
  loading.value = true
  try {
    const [res, tgRes, usbRes] = await Promise.all([
      apiRequest<{
        jobs: CronEntry[]
        telegram: { configured: boolean; enabled: boolean; chat_id?: string }
      }>('/automation/cron'),
      apiRequest<{ configured?: boolean; enabled?: boolean; chat_id?: string; mount?: string; path?: string }>('/telegram').catch(() => null),
      apiRequest<{ storage_devices?: Array<{ mounted?: boolean; mount_point?: string }> }>('/usb/status').catch(() => null),
    ])
    if (res) {
      jobs.value = res.jobs || []
      if (res.telegram) {
        telegramConfigured.value = res.telegram.configured
        telegramEnabled.value = res.telegram.enabled
        if (res.telegram.chat_id) telegramChatId.value = res.telegram.chat_id
      }
    }
    if (tgRes?.mount) {
      telegramMount.value = tgRes.mount
    } else if (!telegramMount.value) {
      const mountedUsb = usbRes?.storage_devices?.find((d) => d.mounted && d.mount_point)
      telegramMount.value = mountedUsb?.mount_point || '/tmp'
    }
    if (tgRes?.path) telegramPath.value = tgRes.path
  } catch (err: any) {
    showNotice('Error loading automation: ' + (err?.message || err), 5000)
  } finally {
    loading.value = false
  }
}

async function addCron() {
  if (!newCron.value.schedule || !newCron.value.command) return
  try {
    const res = await apiRequest<{ jobs: CronEntry[] }>('/automation/cron', {
      method: 'POST',
      body: JSON.stringify(newCron.value),
    })
    if (res?.jobs) jobs.value = res.jobs
    showAddCron.value = false
    showNotice('Scheduled task saved to /etc/crontabs/root!')
  } catch (err: any) {
    showNotice('Add cron error: ' + (err?.message || err), 5000)
  }
}

async function toggleCron(c: CronEntry) {
  try {
    const res = await apiRequest<{ jobs: CronEntry[] }>('/automation/cron', {
      method: 'PATCH',
      body: JSON.stringify({ index: c.index, enabled: !c.enabled }),
    })
    if (res?.jobs) jobs.value = res.jobs
    showNotice(`Scheduled job ${!c.enabled ? 'enabled' : 'disabled'}!`)
  } catch (err: any) {
    showNotice('Toggle error: ' + (err?.message || err), 5000)
  }
}

async function deleteCron(index: number) {
  if (!(await confirmAction({
    title: 'Xóa lịch tự động',
    message: 'Xóa công việc cron này khỏi /etc/crontabs/root? Các lần chạy tự động sau sẽ không còn.',
    confirmLabel: 'Xóa lịch',
    danger: true,
  }))) return
  try {
    const res = await apiRequest<{ jobs: CronEntry[] }>(`/automation/cron?index=${index}`, {
      method: 'DELETE',
    })
    if (res?.jobs) jobs.value = res.jobs
    showNotice('Cron job removed!')
  } catch (err: any) {
    showNotice('Delete error: ' + (err?.message || err), 5000)
  }
}

async function runPreset(preset: string, label: string, cronIndex?: number) {
  const confirmed = await confirmAction({
    title: 'Chạy lệnh trên router',
    message: `Lệnh "${label}" sẽ chạy ngay với quyền root. Chỉ tiếp tục nếu bạn hiểu rõ tác động.`,
    confirmLabel: 'Chạy ngay',
    danger: true,
  })
  if (!confirmed) return
  runningCmd.value = cronIndex !== undefined ? `cron:${cronIndex}` : preset
  runOutput.value = `Running: ${label} …`
  try {
    const res = await apiRequest<{ command: string; output: string; error: string }>('/automation/run', {
      method: 'POST',
      body: JSON.stringify(cronIndex !== undefined ? { preset, cron_index: cronIndex } : { preset }),
    })
    runOutput.value = `$ ${res.command}\n${res.output || '(Command completed with exit status 0)'}${res.error ? '\nError: ' + res.error : ''}`
  } catch (err: any) {
    runOutput.value = 'Execution failed: ' + (err?.message || err)
  } finally {
    runningCmd.value = null
  }
}

async function saveTelegram() {
  try {
    await apiRequest('/telegram', {
      method: 'PUT',
      body: JSON.stringify({
        bot_token: telegramToken.value.trim(),
        chat_id: telegramChatId.value.trim(),
        mount: telegramMount.value || '/tmp',
        path: telegramPath.value || 'downloads',
        enabled: telegramEnabled.value,
      }),
    })
    telegramConfigured.value = true
    showNotice('Telegram Bot configuration saved!')
  } catch (err: any) {
    showNotice('Telegram error: ' + (err?.message || err), 5000)
  }
}

async function testTelegram() {
  telegramTesting.value = true
  try {
    const res = await apiRequest<{ message: string }>('/telegram/test', {
      method: 'POST',
      body: JSON.stringify({
        bot_token: telegramToken.value.trim(),
        chat_id: telegramChatId.value.trim(),
      }),
    })
    showNotice(res.message || 'Test ping sent!')
  } catch (err: any) {
    showNotice('Telegram test error: ' + (err?.message || err), 5000)
  } finally {
    telegramTesting.value = false
  }
}

onMounted(() => {
  void loadAutomation()
})
</script>

<template>
  <div class="view-shell h-full overflow-y-auto p-3 space-y-3 bg-[var(--bg-base)]">
    <!-- Floating Toast Notification (Never shifts layout) -->
    <div v-if="notice" class="r3p-toast r3p-toast-info" role="status" aria-live="polite">
      <div class="flex items-start justify-between gap-3">
        <span class="r3p-toast-text">{{ notice }}</span>
        <button type="button" class="text-sky-300 hover:text-white shrink-0 font-bold" @click="notice = null">✕</button>
      </div>
    </div>

    <!-- Automation Cron Jobs Table -->
    <div class="pro-card">
      <div class="pro-card-header">
        <span class="pro-card-title">{{ t('auto_cron_heading') }}</span>
        <div class="flex items-center gap-2">
          <button type="button" class="btn-secondary text-[11px] py-1 min-w-[92px] justify-center" :disabled="loading" @click="loadAutomation">
            {{ loading ? t('btn_loading') : t('btn_refresh') }}
          </button>
          <button type="button" class="btn-primary text-[11px] py-1 min-w-[154px] justify-center" @click="showAddCron = !showAddCron" :aria-expanded="showAddCron">
            {{ showAddCron ? t('btn_cancel') : t('auto_add_task') }}
          </button>
        </div>
      </div>

      <!-- Add Cron Form -->
      <form v-if="showAddCron" class="mb-3 p-2.5 rounded bg-black/40 border border-sky-500/30 grid grid-cols-1 sm:grid-cols-4 gap-2 items-end" @submit.prevent="addCron">
        <div>
          <label class="block text-[10px] text-gray-400 uppercase mb-1">Lịch Cron (5 trường)</label>
          <input v-model="newCron.schedule" type="text" required class="w-full pro-input mono" placeholder="*/15 * * * *" aria-label="Lịch Cron (5 trường)" />
        </div>
        <div class="sm:col-span-2">
          <label class="block text-[10px] text-gray-400 uppercase mb-1">Lệnh shell</label>
          <input v-model="newCron.command" type="text" required class="w-full pro-input mono" placeholder="/usr/bin/r3p-task.sh" aria-label="Lệnh shell" />
        </div>
        <div class="flex gap-2">
          <input v-model="newCron.description" type="text" class="w-full pro-input" placeholder="Mô tả" aria-label="Mô tả" />
          <button type="submit" class="btn-primary shrink-0 min-w-[68px] justify-center">Lưu</button>
        </div>
      </form>

      <div class="overflow-x-auto">
        <table class="pro-table">
          <thead>
            <tr>
              <th>Biểu thức Cron</th>
              <th>Lệnh thực thi</th>
              <th>Mô tả</th>
              <th>Trạng thái</th>
              <th>Thao tác</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!jobs.length">
              <td colspan="5" class="text-center text-gray-500 py-3">Chưa có lịch cron nào trong /etc/crontabs/root</td>
            </tr>
            <tr v-for="c in jobs" :key="c.index">
              <td class="mono font-semibold text-sky-400">{{ c.schedule }}</td>
              <td class="mono text-gray-200 max-w-sm truncate" :title="c.command">{{ c.command }}</td>
              <td class="text-gray-400 max-w-[220px] truncate" :title="c.description">{{ c.description }}</td>
              <td>
                <span :class="c.enabled ? 'badge badge-green' : 'badge badge-gray'">
                  {{ c.enabled ? 'ĐANG HOẠT ĐỘNG' : 'ĐANG TẮT' }}
                </span>
              </td>
              <td>
                <div class="flex items-center gap-1.5">
                  <button
                    type="button"
                    class="btn-primary text-[10px] py-0.5 px-2 min-w-[82px] justify-center"
                    :disabled="runningCmd === `cron:${c.index}`"
                    @click="runPreset('', c.command, c.index)"
                  >
                    {{ runningCmd === `cron:${c.index}` ? 'Đang chạy…' : '▶ Chạy ngay' }}
                  </button>
                  <button type="button" class="btn-secondary text-[10px] py-0.5 px-2 min-w-[64px] justify-center" @click="toggleCron(c)">
                    {{ c.enabled ? 'Tắt' : 'Bật' }}
                  </button>
                  <button type="button" class="btn-danger text-[10px] py-0.5 px-2 min-w-[58px] justify-center" @click="deleteCron(c.index)"> Xóa </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Integrations Grid: Telegram Bot & Quick System Scripts -->
    <div class="grid grid-cols-1 md:grid-cols-2 gap-3 items-start">
      <!-- Telegram Notifications -->
      <form class="pro-card" @submit.prevent="saveTelegram">
        <div class="pro-card-header">
          <span class="pro-card-title">Tích hợp Telegram Bot</span>
          <span :class="telegramConfigured ? 'badge badge-green' : 'badge badge-gray'">
            {{ telegramConfigured ? 'ĐÃ CẤU HÌNH' : 'CHƯA CẤU HÌNH' }}
          </span>
        </div>

        <div class="space-y-2.5 text-[12px]">
          <div>
            <label class="block text-gray-400 mb-1 text-[11px] uppercase tracking-wider font-semibold">Token API Bot</label>
            <input
              v-model="telegramToken"
              type="password"
              class="w-full pro-input mono"
              :placeholder="telegramConfigured ? '•••••••••••••••• (Saved, enter to replace)' : 'e.g. 123456789:ABCdefGhIJKlmNoPQRsTUVwxyZ'" aria-label="Token API Bot" />
          </div>
          <div>
            <label class="block text-gray-400 mb-1 text-[11px] uppercase tracking-wider font-semibold">Chat ID số</label>
            <input
              v-model="telegramChatId"
              type="text"
              required
              class="w-full pro-input mono"
              placeholder="e.g. 987654321 or -100123456789" aria-label="Chat ID số" />
          </div>
          <label class="flex items-center gap-2 text-gray-300 cursor-pointer select-none pt-1">
            <input v-model="telegramEnabled" type="checkbox" class="accent-sky-500" />
            <span>Kích hoạt Telegram Bot Polling</span>
          </label>

          <div class="flex justify-end gap-2 pt-1">
            <button
              type="button"
              :disabled="telegramTesting"
              class="btn-secondary text-[11px] min-w-[152px] justify-center"
              @click="testTelegram"
            >
              {{ telegramTesting ? 'Đang gửi…' : 'Gửi tin thử' }}
            </button>
            <button type="submit" class="btn-primary text-[11px] min-w-[116px] justify-center">Lưu cấu hình Bot</button>
          </div>
        </div>
      </form>

      <!-- One-Click System Automation Scripts -->
      <div class="pro-card">
        <div class="pro-card-header">
          <span class="pro-card-title">Kịch bản bảo trì & chẩn đoán một chạm</span>
          <span class="badge badge-purple">CHẠY NGAY</span>
        </div>

        <div class="space-y-2 text-[12px]">
          <div class="p-2 rounded bg-black/25 border border-white/5 flex items-center justify-between gap-2">
            <div class="min-w-0">
              <div class="font-medium text-gray-200 truncate">Giải phóng cache bộ nhớ Linux</div>
              <div class="mono text-[10.5px] text-gray-400 truncate">sync; echo 3 > /proc/sys/vm/drop_caches; free -m</div>
            </div>
            <button
              type="button"
              class="btn-secondary text-[11px] min-w-[88px] justify-center shrink-0"
              :disabled="runningCmd === 'flush_ram_cache'"
              @click="runPreset('flush_ram_cache', 'Flush Linux Memory Cache')"
            >
              {{ runningCmd === 'flush_ram_cache' ? 'Đang chạy…' : '▶ Chạy' }}
            </button>
          </div>

          <div class="p-2 rounded bg-black/25 border border-white/5 flex items-center justify-between gap-2">
            <div class="min-w-0">
              <div class="font-medium text-gray-200 truncate">Kiểm tra socket đang lắng nghe</div>
              <div class="mono text-[10.5px] text-gray-400 truncate">netstat -tulnp</div>
            </div>
            <button
              type="button"
              class="btn-secondary text-[11px] min-w-[88px] justify-center shrink-0"
              :disabled="runningCmd === 'listening_sockets'"
              @click="runPreset('listening_sockets', 'Inspect Active Listening Sockets')"
            >
              {{ runningCmd === 'listening_sockets' ? 'Đang chạy…' : '▶ Chạy' }}
            </button>
          </div>

          <div class="p-2 rounded bg-black/25 border border-white/5 flex items-center justify-between gap-2">
            <div class="min-w-0">
              <div class="font-medium text-gray-200 truncate">Nạp lại máy chủ DNS & DHCP</div>
              <div class="mono text-[10.5px] text-gray-400 truncate">/etc/init.d/dnsmasq reload</div>
            </div>
            <button
              type="button"
              class="btn-secondary text-[11px] min-w-[88px] justify-center shrink-0"
              :disabled="runningCmd === 'reload_dnsmasq'"
              @click="runPreset('reload_dnsmasq', 'Reload DNS & DHCP Server')"
            >
              {{ runningCmd === 'reload_dnsmasq' ? 'Đang chạy…' : '▶ Chạy' }}
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Mini Lab Optimizer, UBI NAND Health & Uptime Watchdog -->
    <MiniLabMonitorPanel />

    <!-- Task Execution Output Terminal -->
    <div class="pro-card">
      <div class="pro-card-header">
        <div class="flex items-center gap-2">
          <span class="w-2 h-2 rounded-full" :class="runningCmd ? 'bg-amber-400 animate-ping' : 'bg-emerald-400'"></span>
          <span class="pro-card-title">Kết Quả Thực Thi Nhiệm Vụ (Task Execution Terminal)</span>
        </div>
        <div class="flex items-center gap-2">
          <span v-if="runningCmd" class="badge badge-orange text-[9.5px] font-mono">ĐANG CHẠY: {{ runningCmd }}</span>
          <button v-if="runOutput" type="button" class="btn-secondary text-[10.5px] py-0.5 px-2 cursor-pointer" @click="runOutput = null">Xóa output ✕</button>
        </div>
      </div>
      <pre class="bg-black/60 border border-white/5 rounded p-2.5 mono text-[11px] text-emerald-300 h-28 overflow-y-auto whitespace-pre-wrap leading-relaxed">{{ runOutput || '# Sẵn sàng thực thi. Bấm [▶ Chạy ngay] trên bảng cron hoặc [▶ Chạy] ở kịch bản bảo trì để chạy và xem output trực tiếp tại đây.' }}</pre>
    </div>
  </div>
</template>
