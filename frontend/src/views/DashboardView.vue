<script setup lang="ts">
import { useDashboardData } from '@/composables/useDashboardData'
import DashboardBasic from '@/components/dashboard/DashboardBasic.vue'
import DashboardGlass from '@/components/dashboard/DashboardGlass.vue'
import DashboardBigSur from '@/components/dashboard/DashboardBigSur.vue'
import DashboardLiquid from '@/components/dashboard/DashboardLiquid.vue'

const dashboard = useDashboardData()
const { prefs } = dashboard
</script>

<template>
  <DashboardBasic v-if="prefs.state.uiInterface === 'basic'" :dashboard="dashboard" />
  <DashboardGlass v-else-if="prefs.state.uiInterface === 'glass'" :dashboard="dashboard" />
  <DashboardBigSur v-else-if="prefs.state.uiInterface === 'bigsur'" :dashboard="dashboard" />
  <DashboardLiquid v-else-if="prefs.state.uiInterface === 'liquid'" :dashboard="dashboard" />
  <DashboardBasic v-else :dashboard="dashboard" />
</template>
