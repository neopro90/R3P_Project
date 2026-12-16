<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useSystemStore } from '@/stores/system'
import { useAuthStore } from '@/stores/auth'
import { useUiPreferences, type AccentColor, type HassThemeStyle, type ThemeMode, type UiInterface } from '@/composables/useUiPreferences'
import { copyToClipboard } from '@/composables/useClipboard'
import AppGlassSearch from './AppGlassSearch.vue'

const route = useRoute()
const system = useSystemStore()
const auth = useAuthStore()
const prefs = useUiPreferences()
const checkingNet = ref(false)
const copiedIp = ref(false)
const emit = defineEmits<{ openMobileSidebar: [] }>()

const routeTitleKeys: Record<string, string> = {
  '/': 'title_dashboard',
  '/ai': 'title_ai',
  '/network': 'title_network',
  '/wireless': 'title_wireless',
  '/adblock': 'title_adblock',
  '/firewall': 'title_firewall',
  '/access': 'title_access',
  '/config': 'title_config',
  '/downloads': 'title_downloads',
  '/nas': 'title_nas',
  '/files': 'title_explorer',
  '/apps': 'title_apps',
  '/automation': 'title_automation',
  '/iot': 'title_iot',
  '/plugins': 'title_plugins',
  '/system': 'title_system',
  '/sites': 'title_sites',
}

const currentTitle = computed(() => {
  const key = routeTitleKeys[route.path]
  return key ? prefs.t(key) : 'R3P Home Server'
})

const wanModeLabel = computed(() => {
  const key = system.internet?.wan_mode_key || ''
  const raw = system.internet?.wan_mode || ''
  if (key === 'usb_tether' || raw === 'usb_tether' || raw.includes('USB Tether')) return prefs.t('wan_usb_tether')
  if (key === 'wifi_client' || raw === 'wifi_client' || raw.includes('Wi-Fi Client')) return prefs.t('wan_wifi_client')
  if (key === 'ethernet_wan' || raw === 'ethernet_wan' || raw.includes('Ethernet WAN')) return prefs.t('wan_eth')
  if (key === 'offline' || raw.toLowerCase() === 'offline' || raw.toLowerCase() === 'disconnected') return prefs.t('wan_offline')
  if (system.internet?.wan_iface) return system.internet.wan_iface.toUpperCase()
  return 'WAN'
})

const internetAria = computed(() => {
  const online = system.internet?.online
  return `${prefs.t('recheck_net_tooltip')} · ${wanModeLabel.value}${online ? ' · ' + prefs.t('internet_online') : ' · ' + prefs.t('internet_offline')}`
})

const themeOptions: Array<{ value: ThemeMode; label: string; icon: string }> = [
  { value: 'dark', label: prefs.t('theme_dark'), icon: '🌙' },
  { value: 'light', label: prefs.t('theme_light'), icon: '☀️' },
  { value: 'system', label: 'Theo hệ thống', icon: '💻' },
]

const hassThemes: Array<{
  id: HassThemeStyle
  preview: 'classic' | 'mushroom' | 'neon'
  label: string
  description: string
}> = [
  { id: 'hass-classic', preview: 'classic', label: 'Cổ điển', description: 'Phẳng, gọn, góc nhỏ' },
  { id: 'hass-mushroom', preview: 'mushroom', label: 'Mushroom', description: 'Kính mờ, bo tròn' },
  { id: 'hass-neon', preview: 'neon', label: 'Neon', description: 'Lưới phát sáng, góc vuông' },
]

const interfaceOptions: Array<{ id: UiInterface; label: string; description: string }> = [
  { id: 'basic', label: 'Basic', description: 'Giao diện hiện tại' },
  { id: 'glass', label: 'Glassmorphism', description: 'Glass xanh, bo tròn, nổi lớp' },
  { id: 'bigsur', label: 'Big Sur', description: 'macOS Big Sur, icon đa sắc toàn màn hình' },
  { id: 'liquid', label: 'Liquid Glass', description: 'Kính lỏng iOS 26 / Tahoe, viền quang học' },
]

const accentOptions: Array<{ id: AccentColor; label: string; hex: string }> = [
  { id: 'blue', label: 'Xanh dương', hex: '#0284c7' },
  { id: 'teal', label: 'Xanh ngọc', hex: '#0d9488' },
  { id: 'purple', label: 'Tím', hex: '#7c3aed' },
  { id: 'green', label: 'Xanh lá', hex: '#059669' },
  { id: 'orange', label: 'Cam', hex: '#ea580c' },
]

const showAppearance = ref(false)
const showAccount = ref(false)
const appearanceButton = ref<HTMLButtonElement | null>(null)
const appearancePanel = ref<HTMLElement | null>(null)
const accountButton = ref<HTMLButtonElement | null>(null)
const accountPanel = ref<HTMLElement | null>(null)

async function openAppearance() {
  showAccount.value = false
  showAppearance.value = !showAppearance.value
  if (showAppearance.value) {
    await nextTick()
    appearancePanel.value?.querySelector<HTMLElement>('button')?.focus()
  }
}

async function openAccount() {
  showAppearance.value = false
  showAccount.value = !showAccount.value
  if (showAccount.value) {
    await nextTick()
    accountPanel.value?.querySelector<HTMLElement>('button')?.focus()
  }
}

function closeMenus(returnFocus = false) {
  const wasAppearance = showAppearance.value
  const wasAccount = showAccount.value
  showAppearance.value = false
  showAccount.value = false
  if (returnFocus) {
    if (wasAppearance) appearanceButton.value?.focus()
    else if (wasAccount) accountButton.value?.focus()
  }
}

function handleDocumentClick(event: PointerEvent) {
  if (!showAppearance.value && !showAccount.value) return
  const target = event.target as Node
  const insideAppearance = appearancePanel.value?.contains(target) || appearanceButton.value?.contains(target)
  const insideAccount = accountPanel.value?.contains(target) || accountButton.value?.contains(target)
  if (!insideAppearance) showAppearance.value = false
  if (!insideAccount) showAccount.value = false
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && (showAppearance.value || showAccount.value)) {
    event.preventDefault()
    closeMenus(true)
  }
}

watch(
  () => route.path,
  () => closeMenus(),
)

async function recheckInternet() {
  if (checkingNet.value) return
  checkingNet.value = true
  try {
    await system.refreshInternet(true)
  } finally {
    checkingNet.value = false
  }
}

let copyTimer: ReturnType<typeof setTimeout> | null = null
async function copyExternalIp() {
  const ip = system.internet?.external_ip
  if (!ip || ip === '—') return
  const ok = await copyToClipboard(ip)
  if (ok) {
    copiedIp.value = true
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => {
      copiedIp.value = false
      copyTimer = null
    }, 1500)
  }
}

async function signOut() {
  closeMenus()
  try {
    await auth.logout()
  } catch {
    // auth store exposes the failure through `auth.error`; the UI still
    // returns to login because the local session is cleared in finally.
  }
}

onMounted(() => {
  document.addEventListener('pointerdown', handleDocumentClick)
  window.addEventListener('keydown', handleKeydown)
})

onUnmounted(() => {
  document.removeEventListener('pointerdown', handleDocumentClick)
  window.removeEventListener('keydown', handleKeydown)
  if (copyTimer) clearTimeout(copyTimer)
})
</script>

<template>
  <header class="app-topbar shrink-0 flex items-center gap-2 px-3 lg:px-5 select-none z-40">
    <div class="flex min-w-0 flex-1 items-center gap-2 lg:gap-3">
      <button
        type="button"
        class="icon-button topbar-menu-toggle lg:hidden"
        :aria-label="prefs.t('open_menu_tooltip')"
        :title="prefs.t('open_menu_tooltip')"
        aria-controls="mobile-sidebar"
        @click="emit('openMobileSidebar')"
      >
        <svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 6h16M4 12h16M4 18h16" />
        </svg>
      </button>

      <router-link
        to="/"
        class="topbar-brand hidden md:flex items-center gap-2 shrink-0 no-underline rounded-lg"
        aria-label="R3P Home Server · Trang chủ"
      >
        <span class="brand-mark" aria-hidden="true">R3P</span>
        <span class="hidden xl:flex flex-col leading-tight">
          <span class="text-[12.5px] font-bold" style="color: var(--text-primary)">R3P Home Server</span>
          <span class="text-[10px] font-medium tracking-wide uppercase" style="color: var(--text-muted)">OpenWrt OS</span>
        </span>
      </router-link>
      <span class="topbar-slash hidden md:inline text-sm" style="color: var(--text-faint)" aria-hidden="true">/</span>
      <h1 class="topbar-title min-w-0 flex-1 truncate text-[15px] sm:text-[17px] lg:text-[19px] font-bold" style="color: var(--text-primary)">
        {{ currentTitle }}
      </h1>
      <div v-if="prefs.state.uiInterface === 'bigsur'" class="bigsur-topbar-tabs hidden xl:flex" role="navigation" aria-label="Nhóm nhanh">
        <router-link to="/" class="bigsur-top-tab" :class="{ active: route.path === '/' }">Tổng quan</router-link>
        <router-link to="/network" class="bigsur-top-tab" :class="{ active: route.path.startsWith('/network') || route.path.startsWith('/wireless') }">Mạng</router-link>
        <router-link to="/firewall" class="bigsur-top-tab" :class="{ active: route.path.startsWith('/firewall') || route.path.startsWith('/adblock') }">Bảo mật</router-link>
        <router-link to="/downloads" class="bigsur-top-tab" :class="{ active: route.path.startsWith('/downloads') || route.path.startsWith('/nas') }">Dịch vụ</router-link>
      </div>
      <AppGlassSearch
        v-if="prefs.state.uiInterface === 'glass' || prefs.state.uiInterface === 'bigsur' || prefs.state.uiInterface === 'liquid'"
        class="topbar-glass-search"
      />
    </div>

    <div class="flex items-center gap-1.5 shrink-0">
      <!-- WAN / Internet status -->
      <button
        type="button"
        class="inline-flex items-center gap-1.5 h-[38px] px-2.5 rounded-lg border text-xs font-semibold transition"
        style="background: var(--bg-surface); border-color: var(--border-subtle); color: var(--text-secondary)"
        :title="internetAria"
        :aria-label="internetAria"
        :disabled="checkingNet"
        @click="recheckInternet"
      >
        <span
          class="w-2 h-2 rounded-full shrink-0"
          :class="checkingNet ? 'bg-sky-400 animate-ping' : (system.internet?.online ? 'bg-emerald-400' : 'bg-rose-500')"
          aria-hidden="true"
        ></span>
        <span class="hidden sm:inline max-w-[110px] truncate">
          {{ checkingNet ? prefs.t('checking') : wanModeLabel }}
        </span>
      </button>

      <!-- Public IP (wide screens only) -->
      <button
        v-if="system.internet?.external_ip && system.internet.external_ip !== '—'"
        type="button"
        class="hidden xl:inline-flex items-center gap-1.5 h-[38px] px-2.5 rounded-lg border text-xs font-mono transition max-w-[190px]"
        style="background: var(--bg-surface); border-color: var(--border-subtle); color: var(--text-secondary)"
        :title="system.internet?.isp ? `Nhà mạng: ${system.internet.isp} · Bấm để sao chép IP công khai` : 'Bấm để sao chép IP công khai'"
        aria-label="Sao chép địa chỉ IP công khai"
        @click="copyExternalIp"
      >
        <span style="color: var(--text-muted)">IP</span>
        <span class="truncate" style="color: var(--accent-info)">
          {{ copiedIp ? prefs.t('copied') : system.internet.external_ip }}
        </span>
      </button>

      <!-- Appearance popover -->
      <div class="relative">
        <button
          ref="appearanceButton"
          type="button"
          class="icon-button"
          aria-label="Giao diện: chủ đề, màu nhấn và kiểu hiển thị"
          title="Giao diện"
          aria-haspopup="dialog"
          :aria-expanded="showAppearance"
          aria-controls="appearance-panel"
          @click="openAppearance"
        >
          <svg class="w-[18px] h-[18px]" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" d="M12 3a9 9 0 000 18h1.5a2.5 2.5 0 000-5H13a2 2 0 01-2-2V7a4 4 0 011-1z" />
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" d="M7.5 10.5h.01M7.5 14h.01M10 7.5h.01M14.5 16.5h.01" />
          </svg>
        </button>

        <div
          v-if="showAppearance"
          id="appearance-panel"
          ref="appearancePanel"
          class="app-popover"
          role="dialog"
          aria-label="Tùy chỉnh giao diện"
        >
          <div class="app-popover-section">
            <span class="app-popover-label">Giao diện</span>
            <div class="app-preset interface-preset-grid" role="group" aria-label="Giao diện">
              <button
                v-for="option in interfaceOptions"
                :key="option.id"
                type="button"
                :aria-pressed="prefs.state.uiInterface === option.id"
                :aria-label="`${option.label}: ${option.description}`"
                :title="`${option.label} — ${option.description}`"
                class="interface-preset-card"
                @click="prefs.setUiInterface(option.id)"
              >
                <span class="interface-preview" :class="`interface-preview-${option.id}`" aria-hidden="true"></span>
                <span class="text-[11.5px] font-bold leading-tight">{{ option.label }}</span>
              </button>
            </div>
            <p class="app-popover-hint">
              Basic là mặc định; Glassmorphism kính xanh; Big Sur kiểu macOS; Liquid Glass kính lỏng viền quang học.
            </p>
          </div>

          <div class="app-popover-section">
            <span class="app-popover-label">Chế độ sáng / tối</span>
            <div class="app-segment" role="group" aria-label="Chế độ màu">
              <button
                v-for="option in themeOptions"
                :key="option.value"
                type="button"
                :aria-pressed="prefs.state.theme === option.value"
                @click="prefs.setTheme(option.value)"
              >
                <span aria-hidden="true">{{ option.icon }}</span>
                <span>{{ option.label }}</span>
              </button>
            </div>
          </div>

          <div v-if="prefs.state.uiInterface === 'basic'" class="app-popover-section">
            <span class="app-popover-label">Biến thể Basic</span>
            <div class="app-preset theme-preset-grid" role="group" aria-label="Biến thể Basic">
              <button
                v-for="theme in hassThemes"
                :key="theme.id"
                type="button"
                :aria-pressed="prefs.state.hassStyle === theme.id"
                :aria-label="`${theme.label}: ${theme.description}`"
                :title="`${theme.label} — ${theme.description}`"
                class="theme-preset-card"
                @click="prefs.setHassStyle(theme.id)"
              >
                <span class="theme-preview" :class="`theme-preview-${theme.preview}`" aria-hidden="true"></span>
                <span class="text-[11.5px] font-bold leading-tight">{{ theme.label }}</span>
              </button>
            </div>
            <p class="app-popover-hint">
              Các biến thể Basic dùng chung bố cục hiện tại; khác màu nhấn, bo góc và bề mặt.
            </p>
          </div>

          <div v-if="prefs.state.uiInterface === 'basic'" class="app-popover-section">
            <span class="app-popover-label">Màu nhấn</span>
            <div class="flex flex-wrap gap-3" role="group" aria-label="Màu nhấn">
              <button
                v-for="accent in accentOptions"
                :key="accent.id"
                type="button"
                class="app-swatch"
                :style="{ backgroundColor: accent.hex }"
                :aria-label="`Màu nhấn: ${accent.label}`"
                :title="accent.label"
                :aria-pressed="prefs.state.accent === accent.id"
                @click="prefs.setAccent(accent.id)"
              ></button>
            </div>
          </div>
        </div>
      </div>

      <!-- Account popover -->
      <div class="relative">
        <button
          ref="accountButton"
          type="button"
          class="icon-button gap-1.5 px-2.5"
          aria-label="Tài khoản root: mở menu đăng xuất"
          title="Tài khoản"
          aria-haspopup="dialog"
          :aria-expanded="showAccount"
          aria-controls="account-panel"
          @click="openAccount"
        >
          <svg class="w-[18px] h-[18px]" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" d="M15.75 6.75a3.75 3.75 0 11-7.5 0 3.75 3.75 0 017.5 0zM4.5 20.25a7.5 7.5 0 0115 0" />
          </svg>
          <span class="hidden sm:inline text-xs font-semibold">root</span>
        </button>

        <div
          v-if="showAccount"
          id="account-panel"
          ref="accountPanel"
          class="app-popover"
          role="dialog"
          aria-label="Tài khoản"
        >
          <div class="flex items-center gap-3">
            <span class="brand-mark" aria-hidden="true">R</span>
            <div class="min-w-0">
              <div class="text-sm font-bold">root</div>
              <div class="text-xs" style="color: var(--text-muted)">Quản trị viên · R3P Home Server</div>
            </div>
          </div>
          <div class="app-popover-section">
            <button
              type="button"
              class="btn-danger w-full justify-center"
              @click="signOut"
            >
              Đăng xuất khỏi phiên hiện tại
            </button>
          </div>
        </div>
      </div>
    </div>
  </header>
</template>
