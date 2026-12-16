<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { useSystemStore } from '@/stores/system'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { navGroups } from '@/navigation'

const route = useRoute()
const system = useSystemStore()
const prefs = useUiPreferences()

const collapsed = computed(() => prefs.state.sidebarCollapsed)

function toggleCollapse() {
  prefs.setSidebarCollapsed(!collapsed.value)
}

function isActive(to: string) {
  if (to === '/') return route.path === '/'
  return route.path.startsWith(to)
}
</script>

<template>
  <aside
    class="liquid-sidebar hidden lg:flex"
    :class="{ collapsed }"
    aria-label="Điều hướng Liquid Glass"
  >
    <!-- Top brand header -->
    <div class="liquid-sidebar-header">
      <router-link
        to="/"
        class="liquid-brand"
        aria-label="R3P Home Server · Trang chủ"
        title="R3P Home Server"
      >
        <span class="liquid-brand-orb" aria-hidden="true">R3P</span>
        <span v-if="!collapsed" class="liquid-brand-text">
          <span class="liquid-brand-title">Home Server</span>
          <span class="liquid-brand-sub">Liquid OS</span>
        </span>
      </router-link>

      <button
        type="button"
        class="liquid-collapse-btn"
        :aria-label="collapsed ? prefs.t('expand_tooltip') : prefs.t('collapse_tooltip')"
        :title="collapsed ? prefs.t('expand_tooltip') : prefs.t('collapse_tooltip')"
        :aria-expanded="!collapsed"
        @click="toggleCollapse"
      >
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
          <path
            v-if="collapsed"
            stroke-linecap="round"
            stroke-linejoin="round"
            d="M13 5l7 7-7 7M5 5l7 7-7 7"
          />
          <path
            v-else
            stroke-linecap="round"
            stroke-linejoin="round"
            d="M11 19l-7-7 7-7M19 19l-7-7 7-7"
          />
        </svg>
      </button>
    </div>

    <!-- Scrollable grouped routes -->
    <nav class="liquid-nav-scroll" aria-label="Danh mục chính">
      <section v-for="group in navGroups" :key="group.titleKey" class="liquid-nav-group">
        <h3 v-if="!collapsed" class="liquid-nav-heading">{{ prefs.t(group.titleKey) }}</h3>
        <div v-else class="liquid-nav-divider" aria-hidden="true"></div>
        <router-link
          v-for="item in group.items"
          :key="item.id"
          :to="item.to"
          class="liquid-nav-item"
          :class="{ active: isActive(item.to) }"
          :title="collapsed ? prefs.t(item.labelKey) : undefined"
          :aria-label="collapsed ? prefs.t(item.labelKey) : undefined"
          :aria-current="isActive(item.to) ? 'page' : undefined"
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" :d="item.icon" />
          </svg>
          <span v-if="!collapsed" class="min-w-0 flex-1 truncate">{{ prefs.t(item.labelKey) }}</span>
        </router-link>
      </section>
    </nav>

    <!-- Compact bottom device status pill -->
    <div
      class="liquid-sidebar-footer"
      :title="`${system.hostname || 'R3P-Router'} · ${system.connected ? 'Trực tuyến' : 'Mất kết nối'}`"
    >
      <span
        class="liquid-status-dot"
        :class="system.connected ? 'online' : 'offline'"
        aria-hidden="true"
      ></span>
      <span v-if="!collapsed" class="min-w-0 flex-1 truncate font-semibold">
        {{ system.hostname || 'R3P-Router' }}
      </span>
    </div>
  </aside>
</template>
