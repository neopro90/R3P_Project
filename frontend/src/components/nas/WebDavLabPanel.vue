<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiRequest } from '@/services/api'
import { copyToClipboard } from '@/composables/useClipboard'

interface WebDAVConfig {
  enabled: boolean
  read_only: boolean
  username: string
  password: string
  has_password: boolean
  password_masked?: string
  root_dir: string
}

interface RemoteAccessStatus {
  lan_ip: string
  webdav_url: string
  wireguard_installed: boolean
  wireguard_tools_installed?: boolean
  wireguard_configured?: boolean
  wireguard_interfaces: string[]
  cloudflared_installed: boolean
  tailscale_installed: boolean
}

interface DuplicateGroup {
  sha256: string
  size_bytes: number
  wasted_bytes: number
  files: string[]
}

interface DuplicateResult {
  root: string
  scanned_files: number
  duplicate_groups: DuplicateGroup[]
  total_duplicate_copies: number
  total_wasted_human: string
}

const cfg = ref<WebDAVConfig>({
  enabled: false,
  read_only: true,
  username: 'r3p',
  password: '',
  has_password: false,
  root_dir: '/mnt/sda1/Share',
})
const remote = ref<RemoteAccessStatus>({
  lan_ip: '192.168.1.7',
  webdav_url: 'https://192.168.1.7:8443/dav/',
  wireguard_installed: false,
  wireguard_interfaces: [],
  cloudflared_installed: false,
  tailscale_installed: false,
})
const showPass = ref(false)
const saving = ref(false)
const notice = ref('')
const errMsg = ref('')

const scanningDup = ref(false)
const dupResult = ref<DuplicateResult | null>(null)

async function loadWebDAV() {
  try {
    const res = await apiRequest<{ config: WebDAVConfig; remote_access: RemoteAccessStatus }>('/nas/webdav')
    if (res?.config) {
      cfg.value = { ...cfg.value, ...res.config, password: '' }
    }
    if (res?.remote_access) {
      remote.value = res.remote_access
    }
  } catch {
    // non-fatal on non-OpenWrt dev
  }
}

async function saveWebDAV() {
  saving.value = true
  notice.value = ''
  errMsg.value = ''
  try {
    const res = await apiRequest<{ config: WebDAVConfig; remote_access: RemoteAccessStatus }>('/nas/webdav', {
      method: 'PUT',
      body: JSON.stringify(cfg.value),
    })
    if (res?.config) cfg.value = { ...cfg.value, ...res.config, password: '' }
    if (res?.remote_access) remote.value = res.remote_access
    notice.value = 'Đã lưu cấu hình máy chủ WebDAV Streaming!'
    setTimeout(() => { notice.value = '' }, 4000)
  } catch (e) {
    errMsg.value = (e as Error).message
  } finally {
    saving.value = false
  }
}

async function copyUrl() {
  if (await copyToClipboard(remote.value.webdav_url)) {
    notice.value = `Đã sao chép: ${remote.value.webdav_url}`
    setTimeout(() => { notice.value = '' }, 2500)
  }
}

async function scanDuplicates() {
  scanningDup.value = true
  errMsg.value = ''
  try {
    dupResult.value = await apiRequest<DuplicateResult>('/nas/duplicates')
  } catch (e) {
    errMsg.value = (e as Error).message
  } finally {
    scanningDup.value = false
  }
}

onMounted(() => {
  void loadWebDAV()
})
</script>

<template>
  <div class="pro-card space-y-4">
    <div class="pro-card-header">
      <div class="flex flex-wrap items-center gap-2">
        <span class="pro-card-title">🎬 WebDAV Media Streaming (Direct Play), Truy Cập Từ Xa &amp; Quét Trùng Lặp</span>
        <span class="badge text-[10px]" :class="cfg.enabled ? 'badge-green' : 'badge-gray'">
          {{ cfg.enabled ? (cfg.read_only ? 'WEBDAV: CHỈ ĐỌC' : 'WEBDAV: ĐỌC/GHI') : 'WEBDAV: ĐANG TẮT' }}
        </span>
      </div>
      <div class="flex items-center gap-2">
        <button type="button" class="btn-secondary text-xs py-1 px-2.5" @click="copyUrl">
          📋 Copy URL WebDAV
        </button>
        <button type="button" class="btn-primary text-xs py-1 px-3" :disabled="saving" @click="saveWebDAV">
          {{ saving ? 'Đang lưu…' : 'Lưu WebDAV' }}
        </button>
      </div>
    </div>

    <div v-if="notice" class="p-2.5 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-emerald-300 text-xs">
      ✅ {{ notice }}
    </div>
    <div v-if="errMsg" class="p-2.5 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-300 text-xs">
      ⚠️ {{ errMsg }}
    </div>

    <div class="grid grid-cols-1 lg:grid-cols-12 gap-3">
      <!-- WebDAV Settings -->
      <div class="lg:col-span-8 rounded-xl border p-3 space-y-3" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div class="flex flex-wrap items-center gap-4 text-xs">
          <label class="flex items-center gap-2 font-semibold cursor-pointer">
            <input v-model="cfg.enabled" type="checkbox" class="rounded accent-emerald-500" />
            <span>Bật máy chủ WebDAV nội bộ (<code>/dav/</code>)</span>
          </label>
          <label class="flex items-center gap-2 font-semibold cursor-pointer">
            <input v-model="cfg.read_only" type="checkbox" class="rounded accent-sky-500" />
            <span>Chế độ Chỉ Đọc (an toàn cho VLC / Infuse / Smart TV)</span>
          </label>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-3 gap-2.5">
          <div>
            <label class="block text-[10px] uppercase font-semibold mb-1" style="color: var(--text-muted)">Thư mục gốc</label>
            <input v-model="cfg.root_dir" type="text" class="w-full pro-input mono text-xs" placeholder="/mnt/sda1/Share" />
          </div>
          <div>
            <label class="block text-[10px] uppercase font-semibold mb-1" style="color: var(--text-muted)">Tài khoản WebDAV</label>
            <input v-model="cfg.username" type="text" class="w-full pro-input mono text-xs" placeholder="r3p" />
          </div>
          <div>
            <label class="block text-[10px] uppercase font-semibold mb-1" style="color: var(--text-muted)">Mật khẩu WebDAV</label>
            <div class="flex items-center gap-1.5">
              <input
                v-model="cfg.password"
                :type="showPass ? 'text' : 'password'"
                class="w-full pro-input mono text-xs"
                :placeholder="cfg.has_password ? `Đã lưu (${cfg.password_masked || '••••'})` : 'Tối thiểu 6 ký tự...'"
              />
              <button type="button" class="btn-secondary text-xs py-1 px-2 shrink-0" @click="showPass = !showPass">
                {{ showPass ? 'Ẩn' : 'Hiện' }}
              </button>
            </div>
          </div>
        </div>

        <div class="text-[11.5px] leading-relaxed" style="color: var(--text-muted)">
          URL kết nối trực tiếp: <code class="mono font-semibold" style="color: var(--accent-info)">{{ remote.webdav_url }}</code> — hỗ trợ <b>HTTP Range Seeking</b> xem mượt video 1080p/4K trực tiếp trên VLC, nPlayer, Infuse, Kodi, macOS Finder &amp; Windows không cần transcode CPU.
        </div>
      </div>

      <!-- Remote Access & Duplicate Finder Quick Card -->
      <div class="lg:col-span-4 rounded-xl border p-3 flex flex-col justify-between gap-2.5" style="background: var(--bg-surface); border-color: var(--border-subtle)">
        <div class="space-y-1.5">
          <div class="flex items-center justify-between gap-2">
            <div class="text-xs font-bold uppercase tracking-wider">🌐 Truy cập từ xa (Không mở Port)</div>
            <button type="button" class="btn-secondary text-[10px] py-0.5 px-1.5" @click="loadWebDAV" title="Làm mới trạng thái">🔄</button>
          </div>
          <div class="flex flex-wrap gap-1.5 text-[11px]">
            <span class="badge" :class="remote.wireguard_installed ? 'badge-green' : 'badge-gray'">
              WireGuard: {{ remote.wireguard_installed ? (remote.wireguard_interfaces?.length ? `ON (${remote.wireguard_interfaces.join(',')})` : (remote.wireguard_configured ? 'Đã cấu hình' : 'Đã cài')) : 'Chưa cài' }}
            </span>
            <span class="badge" :class="remote.cloudflared_installed ? 'badge-green' : 'badge-gray'">
              Cloudflared: {{ remote.cloudflared_installed ? 'Sẵn sàng' : 'Chưa cài' }}
            </span>
            <span class="badge" :class="remote.tailscale_installed ? 'badge-green' : 'badge-gray'">
              Tailscale: {{ remote.tailscale_installed ? 'Sẵn sàng' : 'Chưa cài' }}
            </span>
          </div>
          <p class="text-[11px]" style="color: var(--text-muted)">
            Khuyên dùng <b>WireGuard</b> (nhân Linux 6.12 siêu nhẹ) để truy cập SMB, WebDAV và xem video &gt;50 MB từ bên ngoài.
          </p>
        </div>

        <div class="pt-2 border-t flex items-center justify-between gap-2" style="border-color: var(--border-subtle)">
          <span class="text-xs font-semibold">🔍 Quét trùng lặp <code>/mnt/sda1</code></span>
          <button type="button" class="btn-secondary text-xs py-1 px-2.5" :disabled="scanningDup" @click="scanDuplicates">
            {{ scanningDup ? 'Đang quét…' : 'Quét SHA-256' }}
          </button>
        </div>
      </div>
    </div>

    <!-- Read-Only Duplicate Scan Result -->
    <div v-if="dupResult" class="rounded-xl border p-3 space-y-2 text-xs" style="background: var(--bg-surface); border-color: var(--border-subtle)">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span class="font-bold">
          Kết quả quét tại <code>{{ dupResult.root }}</code> ({{ dupResult.scanned_files }} tệp ≥ 10 KB):
          <template v-if="dupResult.duplicate_groups?.length">
            {{ dupResult.duplicate_groups.length }} nhóm trùng — có thể tiết kiệm <b>{{ dupResult.total_wasted_human }}</b>
          </template>
          <template v-else>
            Không có tệp trùng lặp nào!
          </template>
        </span>
        <button type="button" class="btn-secondary text-[11px] py-0.5 px-2" @click="dupResult = null">Đóng ✕</button>
      </div>
      <div v-if="dupResult.duplicate_groups?.length" class="max-h-48 overflow-y-auto space-y-1.5 mono text-[11px]">
        <div v-for="g in dupResult.duplicate_groups" :key="g.sha256" class="p-2 rounded-lg border" style="border-color: var(--border-subtle)">
          <div class="font-semibold" style="color: var(--accent-warning)">
            SHA256 {{ g.sha256 }} · {{ (g.size_bytes / 1024).toFixed(1) }} KB × {{ g.files.length }} bản
          </div>
          <div v-for="f in g.files" :key="f" class="truncate opacity-85">• {{ f }}</div>
        </div>
      </div>
    </div>
  </div>
</template>
