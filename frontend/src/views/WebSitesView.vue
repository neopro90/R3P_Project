<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { apiRequest } from '@/services/api'
import { confirmAction } from '@/composables/useConfirm'

interface WebSiteEntry {
  id: string
  name: string
  mode: 'static' | 'proxy'
  routePrefix: string
  domain?: string
  rootDir?: string
  proxyTarget?: string
  stripPrefix: boolean
  enabled: boolean
  createdAt: string
  updatedAt: string
}

const sites = ref<WebSiteEntry[]>([])
const baseDir = ref('/mnt/sda1/Data/sites')
const loading = ref(false)
const submitting = ref(false)
const notice = ref<string | null>(null)
const errorMsg = ref<string | null>(null)

const newName = ref('')
const newMode = ref<'static' | 'proxy'>('static')
const newPrefix = ref('')
const newDomain = ref('')
const newProxyTarget = ref('http://127.0.0.1:8090')
const newStripPrefix = ref(true)

async function loadSites() {
  loading.value = true
  try {
    const res = await apiRequest<{ baseDir: string; sites: WebSiteEntry[] }>('/sites')
    if (res) {
      baseDir.value = res.baseDir || '/mnt/sda1/Data/sites'
      sites.value = res.sites || []
    }
  } catch (err: any) {
    errorMsg.value = 'Không thể tải danh sách site: ' + (err?.message || err)
  } finally {
    loading.value = false
  }
}

async function createSite() {
  errorMsg.value = null
  notice.value = null
  const name = newName.value.trim()
  if (!name) return
  if (newMode.value === 'proxy' && !newDomain.value.trim()) {
    errorMsg.value = 'Reverse Proxy phải dùng một tên miền riêng để tách khỏi origin của trang quản trị. Vui lòng nhập Domain.'
    return
  }
  submitting.value = true
  try {
    const payload: Record<string, any> = {
      name,
      mode: newMode.value,
      routePrefix: newMode.value === 'proxy' ? '' : newPrefix.value.trim(),
      domain: newDomain.value.trim(),
      stripPrefix: newMode.value === 'proxy' ? false : newStripPrefix.value,
      enabled: true,
    }
    if (newMode.value === 'proxy') {
      payload.proxyTarget = newProxyTarget.value.trim()
    }
    await apiRequest('/sites', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    notice.value = `Đã tạo site "${name}" thành công!`
    newName.value = ''
    newPrefix.value = ''
    newDomain.value = ''
    await loadSites()
    setTimeout(() => { notice.value = null }, 3500)
  } catch (err: any) {
    errorMsg.value = err?.message || String(err)
  } finally {
    submitting.value = false
  }
}

async function toggleSite(site: WebSiteEntry) {
  try {
    await apiRequest(`/sites/${encodeURIComponent(site.id)}`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled: !site.enabled }),
    })
    await loadSites()
  } catch (err: any) {
    errorMsg.value = err?.message || String(err)
  }
}

async function deleteSite(site: WebSiteEntry) {
  if (!(await confirmAction({
    title: 'Xóa cấu hình site',
    message: `Xóa cấu hình site "${site.name}"? Dữ liệu trên ổ đĩa vẫn được giữ an toàn.`,
    confirmLabel: 'Xóa site',
    danger: true,
  }))) return
  try {
    await apiRequest(`/sites/${encodeURIComponent(site.id)}`, { method: 'DELETE' })
    notice.value = `Đã xóa cấu hình site "${site.name}".`
    await loadSites()
    setTimeout(() => { notice.value = null }, 3000)
  } catch (err: any) {
    errorMsg.value = err?.message || String(err)
  }
}

function sitePreviewUrl(site: WebSiteEntry): string {
  if (site.routePrefix) {
    return `${window.location.origin}${site.routePrefix}/`
  }
  if (site.domain) {
    return `${window.location.protocol}//${site.domain}:${window.location.port || (window.location.protocol === 'https:' ? '8443' : '80')}/`
  }
  return '#'
}

onMounted(() => {
  void loadSites()
})
</script>

<template>
  <div class="view-shell h-full w-full overflow-y-auto p-3 space-y-3">
    <div v-if="notice" class="r3p-toast r3p-toast-success" role="status" aria-live="polite">
      <span class="r3p-toast-text">{{ notice }}</span>
      <button type="button" class="text-xs px-1 cursor-pointer" @click="notice = null">✕</button>
    </div>
    <div v-if="errorMsg" class="r3p-toast r3p-toast-error" role="status" aria-live="polite">
      <span class="r3p-toast-text">{{ errorMsg }}</span>
      <button type="button" class="text-xs px-1 cursor-pointer" @click="errorMsg = null">✕</button>
    </div>

    <!-- Header -->
    <div class="pro-card p-4 flex flex-wrap items-center justify-between gap-3">
      <div>
        <div class="pro-card-title">🌐 Nhúng Web / Blog Tĩnh &amp; Reverse Proxy Nhẹ</div>
        <p class="text-xs text-gray-400 mt-1">
          Host trực tiếp blog tĩnh (HTML, Hugo, Astro) từ <code class="mono text-sky-400">{{ baseDir }}</code> hoặc Reverse Proxy tới app nội bộ trong LAN.
        </p>
      </div>
      <button type="button" class="btn-secondary text-xs py-1.5 px-3" :disabled="loading" @click="loadSites">
        🔄 Làm mới
      </button>
    </div>

    <!-- Create Form -->
    <div class="pro-card p-4 space-y-3">
      <div class="pro-card-header">
        <span class="pro-card-title">➕ Thêm Web / Blog Mới</span>
      </div>
      <form class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3 text-xs" @submit.prevent="createSite">
        <div>
          <label class="block text-[11px] text-gray-400 uppercase mb-1">Tên Site (Slug)</label>
          <input v-model="newName" required placeholder="vd: blog-ca-nhan" class="w-full pro-input mono" aria-label="Tên Site (Slug)" />
        </div>
        <div>
          <label class="block text-[11px] text-gray-400 uppercase mb-1">Chế Độ</label>
          <select v-model="newMode" class="w-full pro-input" aria-label="Chế Độ">
            <option value="static">Site tĩnh / Blog (HTML, Hugo, Astro)</option>
            <option value="proxy">Reverse Proxy (Ứng dụng LAN / localhost)</option>
          </select>
        </div>
        <div v-if="newMode === 'static'">
          <label class="block text-[11px] text-gray-400 uppercase mb-1">Đường dẫn (Subpath)</label>
          <input v-model="newPrefix" placeholder="vd: /blog (mặc định /sites/<tên>)" class="w-full pro-input mono" aria-label="Đường dẫn (Subpath)" />
        </div>
        <div>
          <label class="block text-[11px] text-gray-400 uppercase mb-1">
            Domain Riêng <span v-if="newMode === 'proxy'" class="text-amber-300">(bắt buộc)</span><span v-else>(tùy chọn)</span>
          </label>
          <input
            v-model="newDomain"
            required
            placeholder="vd: blog.home.arpa"
            class="w-full pro-input mono"
            :aria-label="newMode === 'proxy' ? 'Domain Riêng (bắt buộc cho Reverse Proxy)' : 'Domain Riêng (tùy chọn)'"
          />
        </div>
        <div v-if="newMode === 'proxy'">
          <label class="block text-[11px] text-gray-400 uppercase mb-1">URL ứng dụng đích (Proxy target)</label>
          <input v-model="newProxyTarget" required placeholder="http://127.0.0.1:8090" class="w-full pro-input mono" aria-label="URL ứng dụng đích (Proxy target)" />
        </div>
        <div v-if="newMode === 'proxy'" class="md:col-span-2 lg:col-span-3 rounded-lg border px-3 py-2 text-[11px] leading-relaxed" style="border-color: var(--info-border); background: var(--info-bg); color: var(--text-secondary)">
          Reverse Proxy bắt buộc truy cập qua Domain riêng để ứng dụng đích có origin tách biệt với API quản trị. Subpath dùng chung origin chỉ áp dụng cho site tĩnh và được sandbox.
        </div>
        <div class="md:col-span-2 lg:col-span-3 flex justify-end">
          <button type="submit" class="btn-primary text-xs py-2 px-4" :disabled="submitting">
            {{ submitting ? 'Đang khởi tạo...' : '🚀 Tạo & Kích Hoạt Site' }}
          </button>
        </div>
      </form>
    </div>

    <!-- Sites List -->
    <div class="pro-card p-4 space-y-3">
      <div class="pro-card-header">
        <span class="pro-card-title">📋 Danh Sách Site Đang Cấu Hình ({{ sites.length }})</span>
      </div>
      <div v-if="sites.length === 0" class="text-xs text-gray-400 py-4 text-center">
        Chưa có site nào. Hãy tạo site đầu tiên ở form phía trên!
      </div>
      <div v-else class="overflow-x-auto">
        <table class="pro-table">
          <thead>
            <tr>
              <th>Tên</th>
              <th>Chế độ</th>
              <th>Đường dẫn / Tên miền</th>
              <th>Nguồn / Đích</th>
              <th>Trạng thái</th>
              <th class="text-right">Thao tác</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in sites" :key="s.id">
              <td class="mono font-semibold">{{ s.name }}</td>
              <td>
                <span class="badge" :class="s.mode === 'static' ? 'badge-blue' : 'badge-purple'">
                  {{ s.mode === 'static' ? 'TĨNH' : 'PROXY' }}
                </span>
              </td>
              <td class="mono text-sky-400">
                <div>{{ s.routePrefix || '—' }}</div>
                <div v-if="s.domain" class="text-[11px] text-gray-400">{{ s.domain }}</div>
              </td>
              <td class="mono text-xs text-gray-300">{{ s.mode === 'static' ? s.rootDir : s.proxyTarget }}</td>
              <td>
                <span class="badge" :class="s.enabled ? 'badge-green' : 'badge-gray'">
                  {{ s.enabled ? 'Đang chạy' : 'Tạm tắt' }}
                </span>
              </td>
              <td class="text-right space-x-1.5 whitespace-nowrap">
                <a
                  v-if="s.enabled"
                  :href="sitePreviewUrl(s)"
                  target="_blank"
                  rel="noopener"
                  class="btn-secondary text-[11px] py-1 px-2 inline-block"
                >
                  🔗 Mở
                </a>
                <button type="button" class="btn-secondary text-[11px] py-1 px-2" @click="toggleSite(s)">
                  {{ s.enabled ? 'Tắt' : 'Bật' }}
                </button>
                <button type="button" class="btn-danger text-[11px] py-1 px-2" @click="deleteSite(s)">
                  Xóa
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
