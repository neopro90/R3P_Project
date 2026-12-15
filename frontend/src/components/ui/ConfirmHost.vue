<script setup lang="ts">
import { confirmState, resolveConfirm } from '@/composables/useConfirm'
</script>

<template>
  <Teleport to="body">
    <div
      v-if="confirmState.open"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="confirm-dialog-title"
      aria-describedby="confirm-dialog-message"
      v-modal="{ onClose: () => resolveConfirm(false) }"
      @click.self="resolveConfirm(false)"
    >
      <div class="modal-panel max-w-md p-5 sm:p-6">
        <div class="flex items-start gap-3">
          <span
            class="mt-0.5 inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-full text-base"
            :style="{
              background: confirmState.danger ? 'var(--danger-bg)' : 'var(--info-bg)',
              color: confirmState.danger ? 'var(--accent-danger)' : 'var(--accent-info)',
              border: `1px solid ${confirmState.danger ? 'var(--danger-border)' : 'var(--info-border)'}`,
            }"
            aria-hidden="true"
          >{{ confirmState.danger ? '!' : '?' }}</span>
          <div class="min-w-0">
            <h2 id="confirm-dialog-title" class="text-base font-bold">{{ confirmState.title }}</h2>
            <p
              id="confirm-dialog-message"
              class="mt-2 text-sm leading-relaxed whitespace-pre-line"
              style="color: var(--text-secondary)"
            >{{ confirmState.message }}</p>
          </div>
        </div>
        <div class="mt-6 flex flex-wrap items-center justify-end gap-2.5">
          <button
            type="button"
            class="btn-secondary"
            data-autofocus
            @click="resolveConfirm(false)"
          >
            {{ confirmState.cancelLabel }}
          </button>
          <button
            type="button"
            :class="confirmState.danger ? 'btn-danger' : 'btn-primary'"
            @click="resolveConfirm(true)"
          >
            {{ confirmState.confirmLabel }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
