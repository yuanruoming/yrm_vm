// A long press on a touch screen is the right click. Browsers disagree on when they send
// "contextmenu" for it (some on release, Safari never), so it is sent here, once per touch.
const HOLD = 500
const MOVED = 10

let touch = null // { x, y, target, timer }
let quiet = false // ignore the browser's own event and the click that follow

function cancel() {
  clearTimeout(touch?.timer)
  touch = null
}

function fire() {
  const { x, y, target } = touch
  touch = null
  const ev = new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: x, clientY: y })
  target.dispatchEvent(ev)
  quiet = ev.defaultPrevented // otherwise the browser does its own thing, such as selecting text
}

function onStart(e) {
  cancel()
  quiet = false
  if (e.touches.length > 1) return
  const { clientX: x, clientY: y } = e.touches[0]
  touch = { x, y, target: e.target, timer: setTimeout(fire, HOLD) }
}

function onMove(e) {
  const { clientX, clientY } = e.touches[0]
  if (touch && Math.hypot(clientX - touch.x, clientY - touch.y) > MOVED) cancel()
}

export function installLongPress() {
  const opts = { capture: true, passive: true }
  window.addEventListener('touchstart', onStart, opts)
  window.addEventListener('touchmove', onMove, opts)
  window.addEventListener('touchend', cancel, opts)
  window.addEventListener('touchcancel', cancel, opts)
  window.addEventListener('contextmenu', (e) => {
    if (!e.isTrusted) return
    if (quiet) {
      e.preventDefault()
      e.stopPropagation()
    } else cancel() // the browser was first
  }, true)
  window.addEventListener('click', (e) => {
    if (!quiet || !e.isTrusted) return
    quiet = false
    e.preventDefault()
    e.stopPropagation()
  }, true)
}
