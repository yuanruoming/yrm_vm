<script setup>
import { toastState, dismiss, holdToasts, pauseToast, resumeToast, splitName } from '../lib/toast'
import Icon from './Icon.vue'

// ---- Swipe to the right to throw a toast away ----
// The element is moved directly; a running task only gives way a little and springs back.
let drag = null // { id, el, x, y, dx, at, speed, active }
let swiped = false // the click that ends a swipe is not a click

function onDown(e, t) {
  swiped = false
  if (e.button || e.target.closest('button')) return
  drag = { id: t.id, el: e.currentTarget, x: e.clientX, y: e.clientY, dx: 0, at: e.timeStamp, speed: 0, active: false }
}
function onMove(e, t) {
  if (!drag || drag.id !== t.id) return
  const raw = e.clientX - drag.x
  if (!drag.active) {
    if (Math.abs(raw) < 6 || Math.abs(raw) < Math.abs(e.clientY - drag.y)) return
    drag.active = true
    drag.el.setPointerCapture(e.pointerId)
    drag.el.style.transition = 'none'
  }
  const dx = raw < 0 || t.kind === 'progress' ? raw / 6 : raw
  drag.speed = (dx - drag.dx) / Math.max(1, e.timeStamp - drag.at)
  Object.assign(drag, { dx, at: e.timeStamp })
  drag.el.style.setProperty('--dx', `${dx}px`)
  drag.el.style.setProperty('--fade', Math.min(1, 1 - dx / drag.el.offsetWidth))
}
function onUp(e, t) {
  const d = drag
  drag = null
  if (!d?.active) return
  swiped = true
  d.el.style.transition = ''
  const far = d.dx > d.el.offsetWidth * 0.35 || (d.dx > 24 && d.speed > 0.4)
  if (e.type === 'pointerup' && t.kind !== 'progress' && far) {
    d.el.classList.add('swiped')
    dismiss(t.id)
  } else {
    d.el.style.removeProperty('--dx')
    d.el.style.removeProperty('--fade')
  }
}

function clickBody(t) {
  if (t.onClick && !swiped) t.onClick()
}

// A leaving toast keeps its place while the others move up.
function holdPlace(el) {
  el.style.top = `${el.offsetTop}px`
}

function runAction(t) {
  if (t.kind !== 'progress') dismiss(t.id) // a running task tells itself how it ended
  t.action?.fn?.()
}
</script>

<template>
  <div class="toast-stack" aria-live="polite" @pointerenter="holdToasts(true)" @pointerleave="holdToasts(false)">
    <TransitionGroup name="tst" @before-leave="holdPlace">
      <div
        v-for="t in toastState.items"
        :key="t.id"
        class="tst"
        :class="[t.kind, { clickable: !!t.onClick }]"
        role="status"
        @click="clickBody(t)"
        @pointerenter="pauseToast(t.id)"
        @pointerleave="resumeToast(t.id)"
        @pointerdown="onDown($event, t)"
        @pointermove="onMove($event, t)"
        @pointerup="onUp($event, t)"
        @pointercancel="onUp($event, t)"
      >
        <span class="tst-ic">
          <span v-if="t.kind === 'progress'" class="tst-spin"></span>
          <Icon v-else :name="t.kind === 'success' ? 'check' : t.kind === 'error' ? 'alert' : 'alert'" :size="15" :stroke="2.4" />
        </span>
        <span v-if="t.name" class="tst-msg parts"><span v-for="(part, i) in splitName(t.message, t.name)" :key="i">{{ part }}</span></span>
        <span v-else class="tst-msg">{{ t.message }}</span>
        <button v-if="t.action" class="tst-act" @click.stop="runAction(t)">{{ t.action.label }}</button>
        <button v-if="t.kind !== 'progress'" class="tst-x" @click.stop="dismiss(t.id)">
          <Icon name="x" :size="13" />
        </button>
      </div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.toast-stack {
  position: fixed;
  /* Centered: the top right corner holds the buttons of the windows. */
  left: 50%;
  top: 18px;
  transform: translateX(-50%);
  z-index: 110;
  width: min(340px, calc(100vw - 36px));
  display: flex;
  flex-direction: column;
  gap: 8px;
  pointer-events: none;
}
.tst {
  pointer-events: auto;
  touch-action: pan-y;
  transform: translateX(var(--dx, 0));
  opacity: var(--fade, 1);
  transition: opacity 0.18s ease, transform 0.18s ease;
  display: flex;
  align-items: center;
  gap: 10px;
  /* Same width for every toast: one line, errors up to two. Hovering shows the rest of a longer text. */
  width: 100%;
  min-height: 44px;
  padding: 8px 10px 8px 12px;
  border-radius: 14px;
  background: rgba(22, 27, 40, 0.96);
  border: 1px solid rgba(255, 255, 255, 0.14);
  box-shadow: 0 12px 34px rgba(0, 0, 0, 0.4);
  backdrop-filter: blur(16px);
  color: #f3f6fc;
  font-size: 12.5px;
  line-height: 1.45;
}
.tst.clickable { cursor: pointer; }
.tst.clickable:hover { background: rgba(30, 36, 52, 0.98); }
.tst-ic {
  width: 24px;
  height: 24px;
  flex: none;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(59, 130, 246, 0.18);
  color: #93c5fd;
}
.tst.success .tst-ic { background: rgba(34, 197, 94, 0.2); color: #86efac; }
.tst.error .tst-ic { background: rgba(239, 68, 68, 0.2); color: #fca5a5; }
.tst.error { border-color: rgba(248, 113, 113, 0.35); }
.tst-msg {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 1;
  overflow: hidden;
}
.tst.error .tst-msg { -webkit-line-clamp: 2; }
/* Only the name gives way, so what happened to it always stays readable. */
.tst-msg.parts { display: flex; white-space: pre; }
.tst-msg.parts span { flex: none; }
.tst-msg.parts span:nth-child(2) { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.tst:hover .tst-msg { -webkit-line-clamp: none; }
.tst:hover .tst-msg.parts { display: block; white-space: pre-wrap; }
.tst-act {
  flex: none;
  padding: 4px 10px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.18);
  background: rgba(255, 255, 255, 0.08);
  color: #fff;
  font-size: 12px;
  cursor: pointer;
}
.tst-act:hover { background: rgba(255, 255, 255, 0.16); }
.tst-x {
  flex: none;
  width: 22px;
  height: 22px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  border: none;
  background: none;
  color: rgba(255, 255, 255, 0.5);
  cursor: pointer;
}
.tst-x:hover { background: rgba(255, 255, 255, 0.1); color: #fff; }
.tst-spin {
  width: 12px;
  height: 12px;
  border-radius: 50%;
  border: 2px solid rgba(147, 197, 253, 0.3);
  border-top-color: #93c5fd;
  animation: tst-rot 0.8s linear infinite;
}
@keyframes tst-rot { to { transform: rotate(360deg); } }

.tst-enter-active, .tst-leave-active, .tst-move { transition: opacity 0.18s ease, transform 0.18s ease; }
.tst-leave-active { position: absolute; }
.tst-enter-from, .tst-leave-to { opacity: 0; transform: translateY(-12px); }
.tst.swiped.tst-leave-to { transform: translateX(110%); }

/* Phone: above the bottom bar, because the top holds the title and the way back. */
.phone .toast-stack { top: auto; bottom: var(--float-bottom); width: calc(100vw - 28px); max-width: 420px; }
.phone .tst { font-size: 14px; min-height: 48px; }
.phone .tst-x { width: 34px; height: 34px; }
.phone .tst-leave-active { position: static; }
</style>
