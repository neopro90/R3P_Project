import type { Directive } from 'vue'

interface ModalBindingValue {
  onClose?: () => void
}

interface ModalElement extends HTMLElement {
  __modalCleanup?: () => void
  __modalOnClose?: () => void
}

const FOCUSABLE_SELECTOR = [
  'a[href]',
  'button:not([disabled])',
  'textarea:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(',')

function focusables(root: HTMLElement): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter((el) => {
    if (el.hasAttribute('hidden') || el.getAttribute('aria-hidden') === 'true') return false
    const style = window.getComputedStyle(el)
    return style.display !== 'none' && style.visibility !== 'hidden' && el.offsetParent !== null
  })
}

export const vModal: Directive<ModalElement, ModalBindingValue | undefined> = {
  mounted(el, binding) {
    const previousActive = document.activeElement as HTMLElement | null
    let focusTimer: ReturnType<typeof setTimeout> | null = null
    el.__modalOnClose = binding.value?.onClose
    if (!el.hasAttribute('tabindex')) el.setAttribute('tabindex', '-1')

    focusTimer = setTimeout(() => {
      const preferred = el.querySelector<HTMLElement>('[data-autofocus]')
      const target = preferred || focusables(el)[0] || el
      target.focus({ preventScroll: true })
    }, 0)

    const handleKeydown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        el.__modalOnClose?.()
        return
      }
      if (event.key !== 'Tab') return
      const items = focusables(el)
      if (items.length === 0) {
        event.preventDefault()
        el.focus({ preventScroll: true })
        return
      }
      const first = items[0]!
      const last = items[items.length - 1]!
      const active = document.activeElement as HTMLElement | null
      if (event.shiftKey) {
        if (!active || active === first || !el.contains(active)) {
          event.preventDefault()
          last.focus()
        }
      } else if (!active || active === last) {
        event.preventDefault()
        first.focus()
      }
    }

    document.addEventListener('keydown', handleKeydown)
    el.__modalCleanup = () => {
      if (focusTimer) clearTimeout(focusTimer)
      document.removeEventListener('keydown', handleKeydown)
      previousActive?.focus?.({ preventScroll: true })
    }
  },
  updated(el, binding) {
    el.__modalOnClose = binding.value?.onClose
  },
  unmounted(el) {
    el.__modalCleanup?.()
    delete el.__modalCleanup
  },
}
