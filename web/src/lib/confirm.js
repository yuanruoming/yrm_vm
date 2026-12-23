import { reactive } from 'vue'

// Single app-wide confirm dialog state, rendered by <ConfirmDialog /> in App.vue.
export const confirmState = reactive({
  open: false,
  title: '',
  message: '',
  confirmText: 'Confirm',
  cancelText: 'Cancel',
  otherText: '',
  danger: false,
  notice: false,
})

let pending = null

/**
 * Show the custom confirm dialog. Resolves true on confirm, false on cancel,
 * 'other' on the optional third button.
 * @param {{title?: string, message?: string, confirmText?: string, cancelText?: string, otherText?: string, danger?: boolean}} opts
 */
export function confirmDialog(opts = {}) {
  if (pending) pending(false)
  Object.assign(confirmState, {
    title: opts.title || 'Are you sure?',
    message: opts.message || '',
    confirmText: opts.confirmText || 'Confirm',
    cancelText: opts.cancelText || 'Cancel',
    otherText: opts.otherText || '',
    danger: !!opts.danger,
    notice: !!opts.notice,
    open: true,
  })
  return new Promise((resolve) => {
    pending = resolve
  })
}

/** Says why something is not possible; only an OK button. */
export const noticeDialog = (title, message) => confirmDialog({ title, message, confirmText: 'OK', notice: true })

export function resolveConfirm(result) {
  confirmState.open = false
  const fn = pending
  pending = null
  if (fn) fn(result)
}
