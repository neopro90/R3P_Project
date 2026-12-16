<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { navGroups } from '@/navigation'

const router = useRouter()
const route = useRoute()
const prefs = useUiPreferences()

const wrap = ref<HTMLElement | null>(null)
const input = ref<HTMLInputElement | null>(null)
const query = ref('')
const open = ref(false)
const activeIndex = ref(0)

const results = computed(() => {
  const items = navGroups.flatMap((group) =>
    group.items.map((item) => ({
      ...item,
      label: prefs.t(item.labelKey),
      groupLabel: prefs.t(group.titleKey),
    })),
  )
  const needle = query.value.trim().toLocaleLowerCase('vi')
  const filtered = needle
    ? items.filter((item) =>
        item.label.toLocaleLowerCase('vi').includes(needle) ||
        item.groupLabel.toLocaleLowerCase('vi').includes(needle) ||
        item.to.toLocaleLowerCase().includes(needle) ||
        item.id.includes(needle),
      )
    : items
  return filtered.slice(0, 8)
})

function setOpen(value: boolean) {
  open.value = value
  if (value) activeIndex.value = 0
}

function chooseResult(item: (typeof results.value)[number] | undefined) {
  if (!item) return
  query.value = ''
  setOpen(false)
  void router.push(item.to)
}

function handleInput() {
  activeIndex.value = 0
  open.value = true
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    setOpen(false)
    input.value?.blur()
    return
  }
  if (!open.value) {
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      setOpen(true)
    }
    return
  }
  if (event.key === 'ArrowDown') {
    event.preventDefault()
    activeIndex.value = Math.min(activeIndex.value + 1, Math.max(0, results.value.length - 1))
  } else if (event.key === 'ArrowUp') {
    event.preventDefault()
    activeIndex.value = Math.max(0, activeIndex.value - 1)
  }
}

function handleOutside(event: PointerEvent) {
  if (!wrap.value?.contains(event.target as Node)) setOpen(false)
}

onMounted(() => document.addEventListener('pointerdown', handleOutside))
onUnmounted(() => document.removeEventListener('pointerdown', handleOutside))

watch(
  () => route.path,
  () => {
    query.value = ''
    setOpen(false)
  },
)
</script>

<template>
  <form class="glass-search" role="search" @submit.prevent="chooseResult(results[activeIndex])">
    <div ref="wrap" class="glass-search-box">
      <span class="glass-search-icon" aria-hidden="true">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8">
          <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-4.35-4.35m0 0A7.5 7.5 0 103.5 10.5a7.5 7.5 0 0013.15 6.15z" />
        </svg>
      </span>
      <input
        ref="input"
        v-model="query"
        type="search"
        class="glass-search-input"
        placeholder="Tìm trang, chức năng…"
        aria-label="Tìm trang, chức năng"
        role="combobox"
        autocomplete="off"
        :aria-expanded="open"
        aria-controls="glass-search-results"
        :aria-activedescendant="open && results.length ? `glass-search-option-${activeIndex}` : undefined"
        @focus="setOpen(true)"
        @input="handleInput"
        @keydown="handleKeydown"
      />

      <div
        v-if="open"
        id="glass-search-results"
        class="glass-search-results"
        role="listbox"
        aria-label="Kết quả tìm kiếm"
      >
        <button
          v-for="(item, index) in results"
          :id="`glass-search-option-${index}`"
          :key="item.id"
          type="button"
          role="option"
          class="glass-search-result"
          :class="{ active: index === activeIndex }"
          :aria-selected="index === activeIndex"
          @mouseenter="activeIndex = index"
          @click="chooseResult(item)"
        >
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" :d="item.icon" />
          </svg>
          <span class="min-w-0 flex-1">
            <span class="glass-search-result-label">{{ item.label }}</span>
            <span class="glass-search-result-group">{{ item.groupLabel }}</span>
          </span>
          <span class="glass-search-enter" aria-hidden="true">↵</span>
        </button>
        <div v-if="!results.length" class="glass-search-empty">Không tìm thấy trang phù hợp.</div>
      </div>
    </div>
  </form>
</template>
