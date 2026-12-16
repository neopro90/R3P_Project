<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useSystemStore } from '@/stores/system'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { navGroups } from '@/navigation'

const props = withDefaults(defineProps<{
  collapsed?: boolean
  isMobile?: boolean
}>(), {
  collapsed: false,
  isMobile: false,
})
const emit = defineEmits<{
  toggle: []
  close: []
}>()

const route = useRoute()
const system = useSystemStore()
const prefs = useUiPreferences()

function isActive(to: string) {
  if (to === '/') return route.path === '/'
  return route.path.startsWith(to)
}

function handleNavClick() {
  if (props.isMobile) {
    emit('close')
  }
}
</script>

<template>
  <aside
    class="flex flex-col h-full select-none shrink-0 transition-all duration-150"
    style="background: var(--bg-sidebar); color: var(--text-primary)"
    :class="[
      isMobile ? 'w-full' : (collapsed ? 'w-[72px]' : 'w-[272px]'),
      !isMobile ? 'border-r' : '',
    ]"
  >
    <!-- Brand header -->
    <div class="h-16 px-4 flex items-center justify-between border-b" style="border-color: var(--border-subtle)">
      <router-link
        to="/"
        class="flex items-center gap-2.5 no-underline min-w-0"
        :aria-label="prefs.t('nav_dashboard')"
        @click="handleNavClick"
      >
        <span class="brand-mark" aria-hidden="true">R3P</span>
        <span v-if="!collapsed || isMobile" class="min-w-0">
          <span class="block text-[15px] font-bold tracking-tight leading-tight truncate">R3P Home Server</span>
          <span class="block text-[10.5px] font-medium tracking-wide uppercase" style="color: var(--text-muted)">OpenWrt OS</span>
        </span>
      </router-link>

      <button
        v-if="isMobile"
        type="button"
        class="icon-button ml-2"
        aria-label="Đóng danh mục điều hướng"
        @click="emit('close')"
      >
        <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12" />
        </svg>
      </button>
      <button
        v-else
        type="button"
        class="icon-button"
        :aria-label="collapsed ? prefs.t('expand_tooltip') : prefs.t('collapse_tooltip')"
        :aria-expanded="!collapsed"
        aria-controls="app-sidebar-nav"
        :title="collapsed ? prefs.t('expand_tooltip') : prefs.t('collapse_tooltip')"
        @click="emit('toggle')"
      >
        <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" :d="collapsed ? 'M13 5l7 7-7 7M5 5l7 7-7 7' : 'M11 19l-7-7 7-7m8 14l-7-7 7-7'" />
        </svg>
      </button>
    </div>

    <!-- Navigation -->
    <nav id="app-sidebar-nav" class="flex-1 overflow-y-auto px-2.5 py-3 space-y-4" aria-label="Điều hướng chính">
      <div v-for="group in navGroups" :key="group.titleKey">
        <div
          v-if="!collapsed || isMobile"
          class="px-2.5 mb-1.5 text-[11px] font-bold uppercase tracking-wider"
          style="color: var(--text-muted)"
        >
          {{ prefs.t(group.titleKey) }}
        </div>
        <div class="space-y-1">
          <router-link
            v-for="item in group.items"
            :key="item.to"
            :to="item.to"
            class="nav-item w-full flex items-center gap-3 px-3 py-2 rounded-lg text-[14.5px] font-medium transition relative no-underline select-none border"
            :class="isActive(item.to) ? 'nav-item-active font-bold' : ''"
            :aria-label="prefs.t(item.labelKey)"
            :aria-current="isActive(item.to) ? 'page' : undefined"
            :title="collapsed && !isMobile ? prefs.t(item.labelKey) : undefined"
            @click="handleNavClick"
          >
            <svg class="w-5 h-5 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" :d="item.icon" />
            </svg>
            <span v-if="!collapsed || isMobile" class="truncate flex-1">{{ prefs.t(item.labelKey) }}</span>
          </router-link>
        </div>
      </div>
    </nav>

    <!-- System status footer -->
    <div
      class="p-3 border-t text-[12px]"
      style="border-color: var(--border-subtle); background: var(--bg-surface)"
      role="status"
      aria-live="polite"
    >
      <div v-if="!collapsed || isMobile" class="space-y-1.5">
        <div class="flex items-center justify-between gap-2" style="color: var(--text-secondary)">
          <span class="flex items-center gap-2 min-w-0">
            <span
              class="w-2.5 h-2.5 rounded-full shrink-0"
              :class="system.connected ? 'bg-emerald-400' : 'bg-red-400'"
              aria-hidden="true"
            ></span>
            <span class="truncate">{{ system.connected ? (system.lanIp || 'Đã kết nối') : prefs.t('disconnected') }}</span>
          </span>
          <span class="mono shrink-0" style="color: var(--text-muted)">{{ system.appVersion }}</span>
        </div>
      </div>
      <div v-else class="flex justify-center">
        <span
          class="w-2.5 h-2.5 rounded-full"
          :class="system.connected ? 'bg-emerald-400' : 'bg-red-400'"
          :aria-label="system.connected ? 'Đã kết nối' : prefs.t('disconnected')"
        ></span>
      </div>
    </div>
  </aside>
</template>
