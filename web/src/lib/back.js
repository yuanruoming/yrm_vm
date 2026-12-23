import { computed, watch } from 'vue'
import { confirmState, resolveConfirm } from './confirm'
import { closeTop, layers } from './escape'
import { closeMenu, menuState } from './menu'
import { isPhone } from './phone'

// The Back button of a phone closes the top layer (menu, dialog, detail page, window)
// like Esc does, and only leaves the page when nothing is open.
// CloseWatcher: Chrome on Android. Elsewhere Back keeps its usual meaning.
const needed = computed(() => isPhone.value && (confirmState.open || menuState.open || layers.value > 0))
let watcher = null

function goBack() {
  if (menuState.open) closeMenu()
  else if (confirmState.open) resolveConfirm(false)
  else closeTop()
}

function arm() {
  if (!needed.value || watcher) return
  watcher = new window.CloseWatcher()
  watcher.onclose = () => {
    watcher = null // one press uses it up
    goBack()
    setTimeout(arm)
  }
}

export function installBackButton() {
  if (!('CloseWatcher' in window)) return
  watch(needed, (on) => {
    if (on) return arm()
    watcher?.destroy()
    watcher = null
  }, { immediate: true })
}
