<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useSystemStore } from '@/stores/system'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { navGroups } from '@/navigation'

const route = useRoute()
const system = useSystemStore()
const prefs = useUiPreferences()

const itemTones: Record<string, string> = {
  dashboard: 'blue',
  ai: 'indigo',
  network: 'sky',
  wireless: 'teal',
  adblock: 'rose',
  firewall: 'amber',
  access: 'violet',
  config: 'slate',
  downloads: 'violet',
  sites: 'sky',
  nas: 'emerald',
  explorer: 'blue',
  apps: 'indigo',
  automation: 'amber',
  iot: 'teal',
  plugins: 'rose',
  system: 'slate',
}

function toneFor(id: string): string {
  return itemTones[id] || 'blue'
}

function isActive(to: string) {
  if (to === '/') return route.path === '/'
  return route.path.startsWith(to)
}
</script>

<template>
  <aside class="bigsur-sidebar hidden lg:flex" aria-label="Điều hướng Big Sur">
    <div class="bigsur-window-bar">
      <div class="bigsur-traffic-lights" aria-hidden="true">
        <span class="bigsur-dot bigsur-dot-red"></span>
        <span class="bigsur-dot bigsur-dot-yellow"></span>
        <span class="bigsur-dot bigsur-dot-green"></span>
      </div>
      <span class="bigsur-window-tag">R3P Home OS</span>
    </div>

    <nav class="bigsur-nav-scroll" aria-label="Danh mục chính">
      <section v-for="group in navGroups" :key="group.titleKey" class="bigsur-nav-group">
        <h3 class="bigsur-nav-heading">{{ prefs.t(group.titleKey) }}</h3>
        <router-link
          v-for="item in group.items"
          :key="item.id"
          :to="item.to"
          class="bigsur-nav-item"
          :class="{ active: isActive(item.to) }"
          :aria-current="isActive(item.to) ? 'page' : undefined"
        >
          <span class="bigsur-nav-squircle" :class="`bigsur-tone-${toneFor(item.id)}`" aria-hidden="true">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" :d="item.icon" />
            </svg>
          </span>
          <span class="min-w-0 flex-1 truncate">{{ prefs.t(item.labelKey) }}</span>
        </router-link>
      </section>
    </nav>

    <div class="bigsur-sidebar-footer">
      <span class="bigsur-status-dot" :class="{ online: system.connected }" aria-hidden="true"></span>
      <span class="min-w-0 flex-1 truncate font-medium">{{ system.lanIp || '192.168.1.7' }}</span>
      <span class="mono bigsur-version">{{ system.appVersion }}</span>
    </div>
  </aside>
</template>
