<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { RouterView, useRoute } from 'vue-router'
import AppSidebar from '@/components/layout/AppSidebar.vue'
import AppTopbar from '@/components/layout/AppTopbar.vue'
import BigSurSidebar from '@/components/layout/BigSurSidebar.vue'
import GlassSidebar from '@/components/layout/GlassSidebar.vue'
import LiquidSidebar from '@/components/layout/LiquidSidebar.vue'
import ConfirmHost from '@/components/ui/ConfirmHost.vue'
import LoginView from '@/views/LoginView.vue'
import { useAuthStore } from '@/stores/auth'
import { useNetworkStore } from '@/stores/network'
import { useSystemStore } from '@/stores/system'
import { useSSE } from '@/composables/useSSE'
import { useUiPreferences } from '@/composables/useUiPreferences'

const route = useRoute()
const auth = useAuthStore()
const network = useNetworkStore()
const system = useSystemStore()
const mobileSidebarOpen = ref(false)
const { connect: connectStream, disconnect: disconnectStream, error: streamError } = useSSE()
const preferences = useUiPreferences()
const collapsed = computed({
  get: () => preferences.state.sidebarCollapsed,
  set: (v: boolean) => preferences.setSidebarCollapsed(v),
})
const colorScheme = window.matchMedia('(prefers-color-scheme: light)')
let refreshTimer: ReturnType<typeof setInterval> | null = null

const bottomNav = [
  { to: '/', icon: '📊', labelKey: 'mobile_overview' },
  { to: '/ai', icon: '🤖', labelKey: 'mobile_ai' },
  { to: '/network', icon: '🌐', labelKey: 'mobile_network' },
  { to: '/downloads', icon: '⬇️', labelKey: 'mobile_downloads' },
] as const

function closeMobileSidebar() {
  mobileSidebarOpen.value = false
}

watch(
  () => route.path,
  () => {
    closeMobileSidebar()
  },
)

watch(
  () => [preferences.state.theme, preferences.state.accent, preferences.state.hassStyle, preferences.state.uiInterface],
  () => preferences.applyTheme(),
  { immediate: true },
)

async function loadOverview() {
  if (document.hidden) return
  await Promise.all([system.refresh(), network.refreshInterfaces(), network.refreshClients()])
}

function stopOverviewTimer() {
  if (refreshTimer !== null) {
    clearInterval(refreshTimer)
    refreshTimer = null
  }
}

function handleVisibilityChange() {
  if (!document.hidden && auth.authenticated) {
    void loadOverview()
  }
}

watch(
  () => auth.authenticated,
  (authenticated) => {
    stopOverviewTimer()
    if (authenticated) {
      connectStream()
      void loadOverview()
      void preferences.syncFromServer()
      refreshTimer = setInterval(() => void loadOverview(), 20_000)
    } else {
      preferences.setServerSync(false)
      disconnectStream()
    }
  },
)

function handleUnauthorized() {
  auth.clearSession()
}

function handleSystemThemeChange() {
  if (preferences.state.theme === 'system') preferences.applyTheme()
}

onMounted(async () => {
  window.addEventListener('r3p:unauthorized', handleUnauthorized)
  colorScheme.addEventListener('change', handleSystemThemeChange)
  document.addEventListener('visibilitychange', handleVisibilityChange)
  await auth.checkSession()
})

onUnmounted(() => {
  window.removeEventListener('r3p:unauthorized', handleUnauthorized)
  colorScheme.removeEventListener('change', handleSystemThemeChange)
  document.removeEventListener('visibilitychange', handleVisibilityChange)
  disconnectStream()
  stopOverviewTimer()
})
</script>

<template>
  <main v-if="auth.checking" class="min-h-full flex items-center justify-center text-sm text-[var(--text-muted)]">
    {{ preferences.t('checking_session') }}
  </main>
  <LoginView v-else-if="!auth.authenticated" />
  <div v-else class="app-shell flex h-screen overflow-hidden relative" :class="{ 'bigsur-shell': preferences.state.uiInterface === 'bigsur' }">
    <a class="skip-link" href="#main-content">Bỏ qua đến nội dung chính</a>

    <div class="bigsur-window-stage">
      <div class="bigsur-window">
        <!-- Desktop persistent sidebar -->
        <BigSurSidebar v-if="preferences.state.uiInterface === 'bigsur'" />
        <GlassSidebar v-else-if="preferences.state.uiInterface === 'glass'" />
        <LiquidSidebar v-else-if="preferences.state.uiInterface === 'liquid'" />
        <AppSidebar
          v-else
          :collapsed="collapsed"
          class="hidden lg:flex"
          @toggle="collapsed = !collapsed"
        />

        <!-- Mobile slide-over drawer -->
        <div
          v-if="mobileSidebarOpen"
          id="mobile-sidebar"
          class="fixed inset-0 z-50 lg:hidden flex"
          role="dialog"
          aria-modal="true"
          aria-label="Danh mục điều hướng"
          v-modal="{ onClose: closeMobileSidebar }"
        >
          <div
            class="fixed inset-0 backdrop-blur-sm transition-opacity"
            style="background: rgba(2, 6, 23, 0.66)"
            aria-hidden="true"
            @click="closeMobileSidebar"
          ></div>
          <div class="relative w-[300px] max-w-[88vw] h-full z-10 shadow-2xl flex flex-col bg-[var(--bg-sidebar)]">
            <AppSidebar
              :collapsed="false"
              :is-mobile="true"
              @close="closeMobileSidebar"
            />
          </div>
        </div>

        <!-- Main workspace column -->
        <div class="bigsur-main-pane flex min-w-0 flex-1 flex-col">
          <AppTopbar @open-mobile-sidebar="mobileSidebarOpen = true" />

          <div
            v-if="streamError"
            class="flex items-center gap-2 px-4 py-2 text-xs font-medium"
            style="background: var(--danger-bg); color: var(--accent-danger); border-bottom: 1px solid var(--danger-border)"
            role="status"
            aria-live="polite"
          >
            <span aria-hidden="true">⚠</span>
            <span>{{ streamError }}</span>
          </div>

          <main id="main-content" class="app-main-scroll" tabindex="-1">
            <RouterView />
          </main>
        </div>
      </div>
    </div>

    <!-- Mobile bottom navigation with safe-area padding -->
    <nav
      class="app-mobile-nav lg:hidden fixed bottom-0 left-0 right-0 z-40 flex items-stretch justify-around px-1 text-[11px] font-medium select-none shadow-2xl"
      aria-label="Điều hướng nhanh"
    >
      <router-link
        v-for="item in bottomNav"
        :key="item.to"
        :to="item.to"
        class="flex flex-col items-center justify-center flex-1 py-1 transition min-h-[48px]"
        :class="route.path === item.to ? 'text-[var(--accent-primary)] font-bold' : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'"
        :aria-current="route.path === item.to ? 'page' : undefined"
      >
        <span class="text-base leading-none" aria-hidden="true">{{ item.icon }}</span>
        <span class="text-[10px] tracking-tight mt-0.5">{{ preferences.t(item.labelKey) }}</span>
      </router-link>
      <button
        type="button"
        class="flex flex-col items-center justify-center flex-1 py-1 text-[var(--text-muted)] hover:text-[var(--accent-primary)] transition min-h-[48px]"
        :aria-expanded="mobileSidebarOpen"
        aria-controls="mobile-sidebar"
        @click="mobileSidebarOpen = true"
      >
        <span class="text-base leading-none" aria-hidden="true">☰</span>
        <span class="text-[10px] tracking-tight mt-0.5">{{ preferences.t('mobile_all_tabs') }}</span>
      </button>
    </nav>

    <ConfirmHost />
  </div>
</template>
