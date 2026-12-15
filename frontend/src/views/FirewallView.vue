<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { apiRequest } from '@/services/api'
import { useSystemStore } from '@/stores/system'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { confirmAction } from '@/composables/useConfirm'

const system = useSystemStore()
const { t } = useUiPreferences()
const defaultLanDest = computed(() => {
  const parts = (system.lanIp || '').split('.')
  return parts.length === 4 ? `${parts[0]}.${parts[1]}.${parts[2]}.100` : '192.168.1.100'
})

interface ZoneItem {
  id: string
  name: string
  input: string
  output: string
  forward: string
  masq: boolean
  mtu_fix: boolean
}

interface RedirectItem {
  id: string
  name: string
  src: string
  src_dport: string
  dest: string
  dest_ip: string
  dest_port: string
  proto: string
  enabled: boolean
}

interface RuleItem {
  id: string
  name: string
  src: string
  dest: string
  proto: string
  dest_port: string
  target: string
  family: string
  enabled: boolean
}

const defaults = ref<Record<string, string>>({})
const zones = ref<ZoneItem[]>([])
const redirects = ref<RedirectItem[]>([])
const rules = ref<RuleItem[]>([])
const conntrackCount = ref(0)
const conntrackMax = ref(16384)
const loading = ref(false)
const notice = ref<string | null>(null)

function showNotice(msg: string, ms = 3500) {
  notice.value = msg
  setTimeout(() => {
    if (notice.value === msg) notice.value = null
  }, ms)
}

const showAddRedirect = ref(false)
const newRedir = ref({ name: '', proto: 'tcp', src_dport: '', dest_ip: defaultLanDest.value, dest_port: '' })

const showAddRule = ref(false)
const newRule = ref({ name: '', src: 'wan', proto: 'tcp', dest_port: '', target: 'ACCEPT' })

async function loadFirewall() {
  loading.value = true
  try {
    const res = await apiRequest<{
      defaults: Record<string, string>
      zones: ZoneItem[]
      redirects: RedirectItem[]
      rules: RuleItem[]
      conntrack_count: number
      conntrack_max: number
    }>('/firewall')
    if (res) {
      defaults.value = res.defaults || {}
      zones.value = res.zones || []
      redirects.value = res.redirects || []
      rules.value = res.rules || []
      conntrackCount.value = res.conntrack_count || 0
      conntrackMax.value = res.conntrack_max || 16384
    }
    if (!newRedir.value.name && (newRedir.value.dest_ip === '192.168.1.100' || newRedir.value.dest_ip === '192.168.2.100')) {
      newRedir.value.dest_ip = defaultLanDest.value
    }
  } catch (err: any) {
    notice.value = 'Error loading firewall: ' + (err?.message || err)
  } finally {
    loading.value = false
  }
}

async function addRedirect() {
  if (!newRedir.value.name || !newRedir.value.src_dport || !newRedir.value.dest_ip) return
  try {
    await apiRequest('/firewall/redirect', {
      method: 'POST',
      body: JSON.stringify(newRedir.value),
    })
    showAddRedirect.value = false
    newRedir.value = { name: '', proto: 'tcp', src_dport: '', dest_ip: defaultLanDest.value, dest_port: '' }
    showNotice('Port forward added and fw4 reloaded!')
    await loadFirewall()
  } catch (err: any) {
    showNotice('Error: ' + (err?.message || err))
  }
}

async function toggleRedirect(r: RedirectItem) {
  try {
    await apiRequest('/firewall/redirect', {
      method: 'PATCH',
      body: JSON.stringify({ id: r.id, enabled: !r.enabled }),
    })
    showNotice(`Port forward '${r.name || r.id}' ${!r.enabled ? 'enabled' : 'disabled'}!`)
    await loadFirewall()
  } catch (err: any) {
    showNotice('Error: ' + (err?.message || err))
  }
}

async function deleteRedirect(id: string) {
  if (!(await confirmAction({
    title: 'Xóa quy tắc chuyển tiếp',
    message: 'Xóa quy tắc chuyển tiếp cổng (DNAT) này? Dịch vụ bên trong sẽ không còn truy cập được từ WAN.',
    confirmLabel: 'Xóa quy tắc',
    danger: true,
  }))) return
  try {
    await apiRequest(`/firewall/redirect?id=${encodeURIComponent(id)}`, { method: 'DELETE' })
    showNotice('Port forward deleted!')
    await loadFirewall()
  } catch (err: any) {
    showNotice('Error: ' + (err?.message || err))
  }
}

async function addRule() {
  if (!newRule.value.name) return
  try {
    await apiRequest('/firewall/rule', {
      method: 'POST',
      body: JSON.stringify(newRule.value),
    })
    showAddRule.value = false
    newRule.value = { name: '', src: 'wan', proto: 'tcp', dest_port: '', target: 'ACCEPT' }
    showNotice('Firewall rule added and fw4 reloaded!')
    await loadFirewall()
  } catch (err: any) {
    showNotice('Error: ' + (err?.message || err))
  }
}

async function toggleRule(r: RuleItem) {
  try {
    await apiRequest('/firewall/rule', {
      method: 'PATCH',
      body: JSON.stringify({ id: r.id, enabled: !r.enabled }),
    })
    showNotice(`Traffic rule '${r.name || r.id}' ${!r.enabled ? 'enabled' : 'disabled'}!`)
    await loadFirewall()
  } catch (err: any) {
    showNotice('Error: ' + (err?.message || err))
  }
}

async function deleteRule(id: string) {
  if (!(await confirmAction({
    title: 'Xóa luật tường lửa',
    message: 'Xóa luật lưu lượng này khỏi cấu hình tường lửa?',
    confirmLabel: 'Xóa luật',
    danger: true,
  }))) return
  try {
    await apiRequest(`/firewall/rule?id=${encodeURIComponent(id)}`, { method: 'DELETE' })
    showNotice('Traffic rule deleted!')
    await loadFirewall()
  } catch (err: any) {
    showNotice('Error: ' + (err?.message || err))
  }
}

onMounted(() => {
  void loadFirewall()
})
</script>

<template>
  <div class="view-shell h-full overflow-y-auto p-3 space-y-3 bg-[var(--bg-base)]">
    <!-- Firewall Overview Stats -->
    <div class="grid grid-cols-2 md:grid-cols-4 gap-2">
      <div class="p-2 rounded bg-black/40 border border-white/5 space-y-0.5">
        <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">{{ t('fw_engine') }}</div>
        <div class="mono text-sm font-bold text-sky-400">nftables (fw4)</div>
        <div class="text-[10px] text-gray-500 truncate">UCI trực tiếp: /etc/config/firewall</div>
      </div>
      <div class="p-2 rounded bg-black/40 border border-white/5 space-y-0.5">
        <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">{{ t('fw_syn_flood') }}</div>
        <div class="mono text-sm font-bold text-emerald-400">{{ defaults.syn_flood === '1' ? 'ĐANG BẬT' : 'ĐANG TẮT' }}</div>
        <div class="text-[10px] text-gray-500 truncate">Chính sách vào mặc định: {{ defaults.input || 'REJECT' }}</div>
      </div>
      <div class="p-2 rounded bg-black/40 border border-white/5 space-y-0.5">
        <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">{{ t('fw_conntrack') }}</div>
        <div class="mono text-sm font-bold text-purple-400">{{ conntrackCount }} / {{ conntrackMax }}</div>
        <div class="text-[10px] text-gray-500 truncate">Phiên nf_conntrack đang hoạt động</div>
      </div>
      <div class="p-2 rounded bg-black/40 border border-white/5 space-y-0.5">
        <div class="text-[10px] text-gray-400 font-bold uppercase tracking-wider">{{ t('fw_rules_redirects') }}</div>
        <div class="mono text-sm font-bold text-amber-400">{{ rules.length }} Luật · {{ redirects.length }} DNAT</div>
        <div class="text-[10px] text-gray-500 truncate">{{ zones.length }} Vùng bảo mật đang hoạt động</div>
      </div>
    </div>

    <div
      v-if="notice"
      class="r3p-toast"
      :class="notice.includes('Error') ? 'r3p-toast-error' : 'r3p-toast-success'"
     role="status" aria-live="polite">
      <span class="r3p-toast-text">{{ notice }}</span>
      <button type="button" class="text-xs opacity-80 hover:opacity-100 px-1 cursor-pointer" @click="notice = null">✕</button>
    </div>

    <!-- Zones Overview -->
    <div class="pro-card">
      <div class="pro-card-header">
        <span class="pro-card-title">Vùng bảo mật tường lửa (UCI)</span>
        <button type="button" class="btn-secondary text-[11px] py-1 min-w-[92px]" :disabled="loading" @click="loadFirewall">
          {{ loading ? 'Đang tải…' : 'Làm mới ↻' }}
        </button>
      </div>
      <div class="overflow-x-auto">
        <table class="pro-table">
          <thead>
            <tr>
              <th>Tên vùng</th>
              <th>Chính sách vào</th>
              <th>Chính sách ra</th>
              <th>Chính sách chuyển tiếp</th>
              <th>Masquerading (NAT)</th>
              <th>MSS Clamping</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="z in zones" :key="z.id">
              <td class="font-semibold text-gray-200 uppercase mono">{{ z.name }}</td>
              <td><span :class="z.input === 'ACCEPT' ? 'badge badge-green' : 'badge badge-red'">{{ z.input }}</span></td>
              <td><span class="badge badge-green">{{ z.output }}</span></td>
              <td><span :class="z.forward === 'ACCEPT' ? 'badge badge-green' : 'badge badge-red'">{{ z.forward }}</span></td>
              <td><span :class="z.masq ? 'badge badge-blue' : 'badge badge-gray'">{{ z.masq ? 'ĐANG BẬT (SNAT)' : 'TẮT' }}</span></td>
              <td><span :class="z.mtu_fix ? 'badge badge-purple' : 'badge badge-gray'">{{ z.mtu_fix ? 'MTU FIX BẬT' : 'TẮT' }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Port Forwarding Rules (DNAT) -->
    <div class="pro-card">
      <div class="pro-card-header">
        <span class="pro-card-title">Chuyển tiếp cổng / DNAT ({{ redirects.length }})</span>
        <button type="button" class="btn-primary text-[12px] py-1 px-3 min-w-[146px]" @click="showAddRedirect = !showAddRedirect" :aria-expanded="showAddRedirect">
          {{ showAddRedirect ? '✕ Hủy' : '+ Thêm chuyển tiếp cổng' }}
        </button>
      </div>

      <!-- Add Redirect Form -->
      <form v-if="showAddRedirect" class="mb-3 p-3 rounded-lg bg-black/40 border border-sky-500/30 grid grid-cols-1 sm:grid-cols-6 gap-2.5 items-end text-xs" @submit.prevent="addRedirect">
        <div>
          <label class="block text-[12px] text-gray-300 font-semibold uppercase mb-1">Tên quy tắc</label>
          <input v-model="newRedir.name" type="text" required class="w-full pro-input" placeholder="e.g. Web-Server" aria-label="Tên quy tắc" />
        </div>
        <div>
          <label class="block text-[12px] text-gray-300 font-semibold uppercase mb-1">Giao thức</label>
          <select v-model="newRedir.proto" class="w-full pro-input mono" aria-label="Giao thức">
            <option value="tcp">TCP</option>
            <option value="udp">UDP</option>
            <option value="tcp udp">TCP + UDP</option>
          </select>
        </div>
        <div>
          <label class="block text-[12px] text-gray-300 font-semibold uppercase mb-1">Cổng WAN (dải)</label>
          <input v-model="newRedir.src_dport" type="text" required class="w-full pro-input mono" placeholder="8080 hoặc 8000-8010" aria-label="Cổng WAN (dải)" />
        </div>
        <div>
          <label class="block text-[12px] text-gray-300 font-semibold uppercase mb-1">IP đích LAN</label>
          <input v-model="newRedir.dest_ip" type="text" required class="w-full pro-input mono" :placeholder="defaultLanDest" aria-label="IP đích LAN" />
        </div>
        <div>
          <label class="block text-[12px] text-gray-300 font-semibold uppercase mb-1">Cổng LAN</label>
          <input v-model="newRedir.dest_port" type="text" class="w-full pro-input mono" placeholder="80 hoặc 8000-8010" aria-label="Cổng LAN" />
        </div>
        <button type="submit" class="btn-primary justify-center py-2 text-[12.5px] font-bold">Lưu DNAT</button>
      </form>

      <div class="overflow-x-auto">
        <table class="pro-table">
          <thead>
            <tr>
              <th>Tên</th>
              <th>Giao thức</th>
              <th>Cổng WAN</th>
              <th>Đích nội bộ</th>
              <th>Trạng thái</th>
              <th>Thao tác</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!redirects.length">
              <td colspan="6" class="text-center text-gray-400 py-4 font-medium"> Chưa có quy tắc chuyển tiếp cổng nào. Bấm "+ Thêm chuyển tiếp cổng" để mở dịch vụ nội bộ. </td>
            </tr>
            <tr v-for="pf in redirects" :key="pf.id">
              <td class="font-semibold text-gray-100 text-xs">{{ pf.name || pf.id }}</td>
              <td><span class="badge badge-blue mono uppercase text-[10px] font-bold">{{ pf.proto }}</span></td>
              <td class="mono font-bold text-sky-300 text-xs">{{ pf.src_dport }}</td>
              <td class="mono text-gray-200 text-xs">{{ pf.dest_ip }}:{{ pf.dest_port || pf.src_dport }}</td>
              <td>
                <span :class="pf.enabled ? 'badge badge-green' : 'badge badge-gray'" class="text-[10px]">
                  {{ pf.enabled ? 'ĐANG HOẠT ĐỘNG' : 'ĐANG TẮT' }}
                </span>
              </td>
              <td>
                <div class="flex items-center gap-1.5">
                  <button type="button" class="btn-secondary text-[10px] py-0.5 px-2 min-w-[58px] cursor-pointer" @click="toggleRedirect(pf)">
                    {{ pf.enabled ? 'Tắt' : 'Bật' }}
                  </button>
                  <button type="button" class="btn-danger text-[10px] py-0.5 px-2 cursor-pointer" @click="deleteRedirect(pf.id)"> Xóa </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Traffic Rules Table -->
    <div class="pro-card">
      <div class="pro-card-header">
        <span class="pro-card-title">Luật lưu lượng tường lửa ({{ rules.length }})</span>
        <button type="button" class="btn-primary text-[11px] min-w-[138px]" @click="showAddRule = !showAddRule" :aria-expanded="showAddRule">
          {{ showAddRule ? '✕ Hủy' : '+ Thêm luật lưu lượng' }}
        </button>
      </div>

      <!-- Add Traffic Rule Form -->
      <form v-if="showAddRule" class="mb-3 p-2.5 rounded bg-black/40 border border-sky-500/30 grid grid-cols-1 sm:grid-cols-6 gap-2 items-end" @submit.prevent="addRule">
        <div>
          <label class="block text-[10px] text-gray-400 uppercase mb-1">Tên quy tắc</label>
          <input v-model="newRule.name" type="text" required class="w-full pro-input" placeholder="e.g. Allow-WireGuard" aria-label="Tên quy tắc" />
        </div>
        <div>
          <label class="block text-[10px] text-gray-400 uppercase mb-1">Vùng nguồn</label>
          <select v-model="newRule.src" class="w-full pro-input mono" aria-label="Vùng nguồn">
            <option value="wan">WAN</option>
            <option value="lan">LAN</option>
          </select>
        </div>
        <div>
          <label class="block text-[10px] text-gray-400 uppercase mb-1">Giao thức</label>
          <select v-model="newRule.proto" class="w-full pro-input mono" aria-label="Giao thức">
            <option value="tcp">TCP</option>
            <option value="udp">UDP</option>
            <option value="icmp">ICMP</option>
            <option value="all">ALL (TCP+UDP+ICMP)</option>
          </select>
        </div>
        <div>
          <label class="block text-[10px] text-gray-400 uppercase mb-1">Cổng đích</label>
          <input v-model="newRule.dest_port" type="text" class="w-full pro-input mono" placeholder="51820" aria-label="Cổng đích" />
        </div>
        <div>
          <label class="block text-[10px] text-gray-400 uppercase mb-1">Hành động</label>
          <select v-model="newRule.target" class="w-full pro-input mono" aria-label="Hành động">
            <option value="ACCEPT">ACCEPT</option>
            <option value="DROP">DROP</option>
            <option value="REJECT">REJECT</option>
          </select>
        </div>
        <button type="submit" class="btn-primary justify-center py-1.5">Lưu luật</button>
      </form>

      <div class="overflow-x-auto max-h-64">
        <table class="pro-table">
          <thead>
            <tr>
              <th>Tên quy tắc</th>
              <th>Nguồn</th>
              <th>Giao thức</th>
              <th>Cổng</th>
              <th>Hành động</th>
              <th>Trạng thái</th>
              <th>Thao tác</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in rules" :key="r.id">
              <td class="font-medium text-gray-200">{{ r.name || r.id }}</td>
              <td class="mono uppercase text-gray-300">{{ r.src || 'any' }}</td>
              <td class="mono uppercase text-sky-300">{{ r.proto || 'all' }}</td>
              <td class="mono text-gray-300">{{ r.dest_port || 'any' }}</td>
              <td>
                <span :class="r.target === 'ACCEPT' ? 'badge badge-green' : 'badge badge-red'">
                  {{ r.target }}
                </span>
              </td>
              <td>
                <span :class="r.enabled ? 'badge badge-blue' : 'badge badge-gray'">
                  {{ r.enabled ? 'ĐANG BẬT' : 'TẮT' }}
                </span>
              </td>
              <td>
                <div class="flex items-center gap-1.5">
                  <button type="button" class="btn-secondary text-[10px] py-0.5 px-2 min-w-[58px]" @click="toggleRule(r)">
                    {{ r.enabled ? 'Tắt' : 'Bật' }}
                  </button>
                  <button type="button" class="btn-danger text-[10px] py-0.5 px-2" @click="deleteRule(r.id)"> Xóa </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
