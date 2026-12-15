import { reactive } from 'vue'

export interface ConfirmOptions {
  title?: string
  message: string
  confirmLabel?: string
  cancelLabel?: string
  danger?: boolean
}

export interface ConfirmState extends Required<Omit<ConfirmOptions, 'danger'>> {
  open: boolean
  danger: boolean
  resolve: ((value: boolean) => void) | null
}

export const confirmState = reactive<ConfirmState>({
  open: false,
  title: 'Xác nhận thao tác',
  message: '',
  confirmLabel: 'Xác nhận',
  cancelLabel: 'Hủy',
  danger: false,
  resolve: null,
})

/**
 * Promise-based confirmation dialog. Use for destructive or availability
 * affecting actions so the product does not depend on native `window.confirm`.
 */
export function confirmAction(options: string | ConfirmOptions): Promise<boolean> {
  const normalized: ConfirmOptions = typeof options === 'string' ? { message: options } : options
  if (confirmState.resolve) confirmState.resolve(false)
  return new Promise<boolean>((resolve) => {
    confirmState.open = true
    confirmState.title = normalized.title || 'Xác nhận thao tác'
    confirmState.message = normalized.message
    confirmState.confirmLabel = normalized.confirmLabel || 'Xác nhận'
    confirmState.cancelLabel = normalized.cancelLabel || 'Hủy'
    confirmState.danger = Boolean(normalized.danger)
    confirmState.resolve = resolve
  })
}

export function resolveConfirm(value: boolean) {
  const resolve = confirmState.resolve
  confirmState.resolve = null
  confirmState.open = false
  resolve?.(value)
}
