import { reactive } from 'vue'

// App-wide toast stack, rendered by <ToastHost /> in App.vue. The newest is on top.
// kinds: success | error | info | progress
export const toastState = reactive({ items: [] })

let seq = 0

// While the pointer is on a toast, new ones wait: they would push it away from under it.
let held = false
const waiting = []
const findToast = (id) => toastState.items.find((t) => t.id === id) || waiting.find((t) => t.id === id)

export function holdToasts(on) {
  held = on
  if (on) return
  for (const t of waiting.splice(0)) {
    toastState.items.unshift(t)
    countDown(t)
  }
}

// Errors stay a little longer; progress stays until it is replaced.
const TTL = { success: 4000, info: 4000, error: 5000, progress: 0 }
function countDown(t) {
  if (t.ttl > 0) timers.set(t.id, { remaining: t.ttl, started: Date.now(), handle: setTimeout(() => dismiss(t.id), t.ttl) })
}

// opts.replace: id of a toast (usually progress) that turns into this one in place.
function push(kind, message, opts = {}) {
  const fields = {
    kind,
    message,
    name: opts.name || '', // part of the message that is shortened when the line is full
    action: opts.action || null, // { label, fn }
    onClick: opts.onClick || null,
    ttl: opts.duration ?? TTL[kind],
  }
  const old = opts.replace && findToast(opts.replace)
  const id = old ? old.id : ++seq
  if (old) {
    clearTimeout(timers.get(id)?.handle)
    timers.delete(id)
    Object.assign(old, fields)
    if (!waiting.includes(old)) countDown(old)
  } else {
    const t = reactive({ id, ...fields })
    if (held && toastState.items.length) waiting.push(t)
    else {
      toastState.items.unshift(t)
      countDown(t)
    }
  }
  return id
}

// Auto-dismiss timers; hovering a toast pauses its countdown.
const timers = new Map()

export function pauseToast(id) {
  const t = timers.get(id)
  if (!t || !t.handle) return
  clearTimeout(t.handle)
  t.handle = 0
  t.remaining = Math.max(1500, t.remaining - (Date.now() - t.started))
}

export function resumeToast(id) {
  const t = timers.get(id)
  if (!t || t.handle) return
  t.started = Date.now()
  t.handle = setTimeout(() => dismiss(id), t.remaining)
}

export function dismiss(id) {
  const t = timers.get(id)
  if (t) clearTimeout(t.handle)
  timers.delete(id)
  for (const list of [toastState.items, waiting]) {
    const i = list.findIndex((t) => t.id === id)
    if (i >= 0) list.splice(i, 1)
  }
  if (!toastState.items.length) holdToasts(false) // the pointer has nothing left to be on
}

// Change the text of a toast that is still showing (e.g. progress counts).
export function updateToast(id, message) {
  const item = findToast(id)
  if (item) item.message = message
}

// "Stopping web…" with the name "web" → ['Stopping ', 'web…', '']
// (a final … belongs to the name, or a shortened name would end in two)
export function splitName(message, name) {
  const at = name ? message.indexOf(name) : -1
  if (at < 0) return [message]
  const rest = message.slice(at + name.length)
  return rest === '…' ? [message.slice(0, at), `${name}…`, ''] : [message.slice(0, at), name, rest]
}

export const toast = {
  success: (msg, opts) => push('success', msg, opts),
  info: (msg, opts) => push('info', msg, opts),
  // Errors stay 5s (paused while hovered).
  error: (msg, opts) => push('error', msg, opts),
  // A sticky "working…" toast; end it with success / error and { replace: id }, or dismiss(id).
  progress: (msg, opts) => push('progress', msg, opts),
  update: updateToast,
  dismiss,
}
