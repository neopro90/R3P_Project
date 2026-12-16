<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useSystemStore } from '@/stores/system'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { navGroups } from '@/navigation'

const route = useRoute()
const system = useSystemStore()
const prefs = useUiPreferences()

function isActive(to: string) {
  if (to === '/') return route.path === '/'
  return route.path.startsWith(to)
}
</script>

<template>
  <div class="glass-sidebar hidden lg:flex">
    <aside class="glass-nav-panel" aria-label="Điều hướng chính">
      <div class="glass-nav-header">
        <router-link
          to="/"
          class="glass-brand-row"
          aria-label="R3P Home Server · Trang chủ"
          title="R3P Home Server"
        >
          <span class="brand-mark glass-brand-mark" aria-hidden="true">R3P</span>
          <div class="min-w-0">
            <p class="glass-nav-kicker">R3P HOME SERVER</p>
            <h2 class="glass-nav-title">Bảng quản trị</h2>
          </div>
        </router-link>
      </div>

      <nav class="glass-nav-list" aria-label="Điều hướng chính">
        <section
          v-for="group in navGroups"
          :id="`glass-nav-${group.titleKey}`"
          :key="group.titleKey"
          class="glass-nav-section"
        >
          <h3 class="glass-nav-section-title">{{ prefs.t(group.titleKey) }}</h3>
          <router-link
            v-for="item in group.items"
            :key="item.id"
            :to="item.to"
            class="glass-nav-link"
            :class="{ active: isActive(item.to) }"
            :aria-current="isActive(item.to) ? 'page' : undefined"
          >
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
              <path stroke-linecap="round" stroke-linejoin="round" :d="item.icon" />
            </svg>
            <span class="min-w-0 truncate">{{ prefs.t(item.labelKey) }}</span>
          </router-link>
        </section>
      </nav>

      <div class="glass-nav-footer">
        <span class="glass-nav-status" :class="{ online: system.connected }" aria-hidden="true"></span>
        <span class="min-w-0 truncate">{{ system.connected ? (system.lanIp || 'Đã kết nối') : 'Mất kết nối' }}</span>
        <span class="glass-nav-version mono">{{ system.appVersion }}</span>
      </div>
    </aside>
  </div>
</template>
