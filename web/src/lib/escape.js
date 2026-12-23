import { onUnmounted, ref, watch } from 'vue'

// Esc closes only the topmost layer. Each open window/dialog pushes its close
// handler; the most recently opened one wins. ConfirmDialog and MenuHost catch
// Esc earlier (capture phase) and stop it, so they always come first.
// Pages stay below windows on top of them, also when a page is created later because
// the layout changed (phone / desktop).
const stack = [] // { close, page }
export const layers = ref(0) // how many are open

export const closeTop = () => stack[stack.length - 1]?.close()

function onKey(e) {
  if (e.key !== 'Escape' || e.defaultPrevented || !stack.length) return
  // Keep Esc for programs running in the web terminal (vim, less, …).
  if (e.target?.closest?.('.xterm')) return
  e.preventDefault()
  closeTop()
}

if (typeof window !== 'undefined') window.addEventListener('keydown', onKey)

// useEscape(() => props.open, () => emit('close'))
export function useEscape(isOpen, onEscape, { page = false } = {}) {
  const handler = { close: () => onEscape(), page }
  let active = false
  const remove = () => {
    const i = stack.lastIndexOf(handler)
    if (i >= 0) stack.splice(i, 1)
    layers.value = stack.length
    active = false
  }
  watch(isOpen, (open) => {
    if (open && !active) {
      const above = page ? stack.findIndex((h) => !h.page) : -1
      stack.splice(above < 0 ? stack.length : above, 0, handler)
      layers.value = stack.length
      active = true
    } else if (!open && active) {
      remove()
    }
  }, { immediate: true })
  onUnmounted(remove)
}

export function escapeStackEmpty() {
  return stack.length === 0
}
