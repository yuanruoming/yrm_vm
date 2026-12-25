<script setup>
// The screen of a virtual machine, on the whole page. Keys belong to the virtual machine,
// so Esc does not close it here.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import RFB from '@novnc/novnc'
import { roomForBars } from '../lib/bars'
import { useEscape } from '../lib/escape'
import { isOn, STATES } from '../lib/format'
import { isPhone } from '../lib/phone'
import { toast } from '../lib/toast'
import { MODIFIERS, normalize, problem, typeText } from '../lib/typing'
import { findVm, host, mainAction, moreActions, run } from '../lib/vms'
import ActionMenu from './ActionMenu.vue'
import BaseModal from './BaseModal.vue'
import Icon from './Icon.vue'

const props = defineProps({ id: String })
const emit = defineEmits(['close'])
const target = ref(null)
const vm = computed(() => findVm(props.id))
const on = computed(() => isOn(vm.value))
const link = reactive({ state: 'idle', reason: '' }) // idle | connecting | connected | lost
let rfb = null

const MODE = 'yrm_vm_fit'
const fit = ref(localStorage.getItem(MODE) !== '0')
watch(fit, (yes) => {
  localStorage.setItem(MODE, yes ? '1' : '0')
  if (rfb) rfb.scaleViewport = yes
  arrange()
  focus()
})

// At 100% a screen that is too large scrolls. It starts at the bottom left, where a console
// has its cursor.
function arrange() {
  const scroller = target.value?.firstElementChild
  const canvas = scroller?.querySelector('canvas')
  if (!canvas) return
  const room = fit.value ? { bottom: 0, right: 0 } : roomForBars({ width: canvas.offsetWidth, height: canvas.offsetHeight }, target.value.getBoundingClientRect())
  scroller.style.padding = `0 ${room.right}px ${room.bottom}px 0`
  scroller.scrollTo(0, scroller.scrollHeight)
}
const sizes = new ResizeObserver(arrange)

const focus = () => nextTick(() => rfb?.focus())

function connect() {
  drop()
  Object.assign(link, { state: 'connecting', reason: '' })
  const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/vms/${props.id}/screen`)
  let reason = ''
  ws.addEventListener('close', (e) => { reason = e.reason })
  const mine = new RFB(target.value, ws)
  rfb = mine
  mine.scaleViewport = fit.value
  mine.background = 'transparent'
  sizes.disconnect()
  sizes.observe(target.value)
  sizes.observe(target.value.querySelector('canvas'))
  mine.addEventListener('connect', () => {
    if (rfb !== mine) return
    link.state = 'connected'
    focus()
  })
  mine.addEventListener('disconnect', () => {
    if (rfb !== mine) return
    rfb = null
    // The reason arrives with the close event, which may come right after this one.
    setTimeout(() => {
      if (!rfb) Object.assign(link, { state: 'lost', reason })
    })
  })
}

function drop() {
  const old = rfb
  rfb = null
  old?.disconnect()
  link.state = 'idle'
}

onMounted(() => on.value && connect())
onBeforeUnmount(() => {
  drop()
  sizes.disconnect()
  document.removeEventListener('fullscreenchange', onFull)
  if (document.fullscreenElement) document.exitFullscreen()
})
watch(on, (yes) => (yes ? connect() : drop()))
watch(() => host.loaded && !vm.value, (gone) => gone && emit('close')) // deleted

const full = ref(false)
const onFull = () => {
  full.value = !!document.fullscreenElement
  focus()
}
document.addEventListener('fullscreenchange', onFull)
function toggleFull() {
  if (document.fullscreenElement) document.exitFullscreen()
  // The whole page, not only this view: menus, dialogs and toasts are outside of it.
  else document.documentElement.requestFullscreen().catch(() => {})
}
useEscape(() => isPhone.value, () => emit('close')) // the Back button

const asking = ref(false)
const typing = ref(false)
const text = ref('')
const error = ref('')
const area = ref(null)
watch(asking, (open) => {
  error.value = ''
  if (open) nextTick(() => area.value?.focus())
  else focus()
})

function send() {
  const value = normalize(text.value)
  if (!value) return
  error.value = problem(value)
  if (error.value) return
  asking.value = false
  text.value = ''
  type(value)
}

async function type(value) {
  typing.value = true
  const to = rfb
  let cancelled = false
  const lost = () => rfb !== to || link.state !== 'connected'
  // Short text is done before anyone could read this.
  let progress = 0
  const slow = setTimeout(() => {
    progress = toast.progress('Typing…', { action: { label: 'Stop', fn: () => { cancelled = true } } })
  }, 500)
  const ok = await typeText(value, (...key) => to.sendKey(...key), () => cancelled || lost())
  clearTimeout(slow)
  typing.value = false
  if (ok) progress && toast.success('Text sent', { replace: progress })
  else if (!cancelled) toast.error('The connection was lost while typing', { replace: progress })
  focus()
}

// Ctrl+Shift+V types the clipboard, like in a terminal. Ctrl+V stays with the virtual
// machine. A page on plain HTTP may not read the clipboard, but it may receive a paste:
// the shortcut is let through while a hidden field has the cursor.
const catcher = ref(null)
let catching = 0
function onKey(e) {
  if (!e.ctrlKey || !e.shiftKey || e.altKey || e.code !== 'KeyV') return
  e.stopPropagation()
  if (e.repeat || !ready.value || typing.value) return e.preventDefault()
  catcher.value.value = ''
  catcher.value.focus()
  clearTimeout(catching)
  catching = setTimeout(focus, 500) // nothing to paste
}
function onPaste(e) {
  e.preventDefault()
  clearTimeout(catching)
  focus()
  const value = normalize(e.clipboardData?.getData('text/plain') || '')
  if (!value || !ready.value || typing.value) return
  const wrong = problem(value)
  if (wrong) return toast.error(wrong)
  for (const [keysym, code] of MODIFIERS) rfb.sendKey(keysym, code, false)
  type(value)
}

const ready = computed(() => link.state === 'connected')
const menu = computed(() => vm.value ? [
  { label: 'Send Text', icon: 'edit', disabled: !ready.value || typing.value, action: () => { asking.value = true } },
  { label: 'Ctrl+Alt+Del', icon: 'terminal', disabled: !ready.value, action: () => { rfb?.sendCtrlAltDel(); focus() } },
  { sep: true },
  { ...mainAction(vm.value), danger: false, disabled: !!host.busy[props.id], action: () => run(vm.value, mainAction(vm.value).action) },
  ...moreActions(vm.value),
] : [])
</script>
<template>
  <section class="sv" :aria-label="vm?.name">
    <header class="sv-head">
      <button class="icon-btn" aria-label="Back" @click="emit('close')"><Icon name="back" :size="18" /></button>
      <span class="sv-name">{{ vm?.name }}</span>
      <span v-if="vm" class="pill" :class="vm.state"><i></i>{{ STATES[vm.state] }}</span>
      <span class="sv-space"></span>
      <div v-if="!isPhone" class="seg">
        <button :class="{ on: fit }" @click="fit = true">Fit</button>
        <button :class="{ on: !fit }" @click="fit = false">100%</button>
      </div>
      <button v-if="!isPhone" class="icon-btn" :aria-label="full ? 'Exit full screen' : 'Full screen'" @click="toggleFull"><Icon :name="full ? 'shrink' : 'expand'" :size="16" /></button>
      <ActionMenu :items="menu" />
    </header>
    <div class="sv-body" @keydown.capture="onKey">
      <textarea ref="catcher" class="sv-catcher" tabindex="-1" aria-hidden="true" @paste="onPaste"></textarea>
      <div ref="target" class="sv-screen" :class="{ hidden: !ready }"></div>
      <div v-if="!ready" class="sv-note">
        <template v-if="!on">
          <p>{{ vm?.name }} is off</p>
          <button class="btn start" :class="{ busy: host.busy[id] }" :disabled="!vm || !!host.busy[id]" @click="run(vm, 'start')"><Icon name="play" :size="12" />Start</button>
        </template>
        <template v-else-if="link.state === 'lost'">
          <p>The screen was disconnected</p>
          <p v-if="link.reason" class="sv-reason">{{ link.reason }}</p>
          <button class="btn primary" @click="connect">Connect Again</button>
        </template>
        <p v-else>Connecting…</p>
      </div>
    </div>
    <BaseModal :open="asking" title="Send Text" :width="520" form :error="error" @close="asking = false" @submit="send">
      <textarea ref="area" v-model="text" class="text-in sv-text" rows="7" spellcheck="false" aria-label="Text" @keydown.ctrl.enter.prevent="send"></textarea>
      <template #footer>
        <button type="button" class="btn" @click="asking = false">Cancel</button>
        <button type="submit" class="btn primary" :disabled="!text">Send</button>
      </template>
    </BaseModal>
  </section>
</template>
<style scoped>
.sv { position: fixed; inset: 0; z-index: 60; display: flex; flex-direction: column; background: #06080d; }
.sv-head { flex: none; display: flex; align-items: center; gap: 10px; height: 48px; padding: 0 12px 0 8px; border-bottom: 1px solid var(--c-border); background: #111725; }
.sv-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fs-lg); font-weight: 600; }
.sv-space { flex: 1; }
.sv-head .seg { align-self: center; }
.sv-body { position: relative; flex: 1; min-height: 0; }
.sv-catcher { position: absolute; width: 1px; height: 1px; opacity: 0; pointer-events: none; }
.sv-screen { position: absolute; inset: 0; }
.sv-screen.hidden { visibility: hidden; }
.sv-note { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 14px; padding: 20px; text-align: center; color: var(--c-text-2); }
.sv-reason { max-width: 460px; font-size: var(--fs-sm); color: var(--c-text-3); }
.sv-text { width: 100%; resize: none; line-height: 1.5; font-family: ui-monospace, Consolas, monospace; }
</style>
