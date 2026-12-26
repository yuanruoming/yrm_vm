<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { isOn, memory, rate, STATES, usage } from '../lib/format'
import { openContextMenu } from '../lib/menu'
import { onScreen } from '../lib/phone'
import { exportVm, host, isExported, mainAction, moreActions, remove, run } from '../lib/vms'
import ActionMenu from './ActionMenu.vue'
import Icon from './Icon.vue'

const props = defineProps({ vm: Object, live: Boolean })
const emit = defineEmits(['open', 'edit', 'snapshots'])
const main = computed(() => mainAction(props.vm))
const busy = computed(() => !!host.busy[props.vm.id] || isExported(props.vm))
const on = computed(() => isOn(props.vm))

// A small picture of the screen, only while the list is looked at.
const EVERY = 10 * 1000
const picture = ref('')
let timer = 0
let round = 0
function show(blob) {
  if (picture.value) URL.revokeObjectURL(picture.value)
  picture.value = blob ? URL.createObjectURL(blob) : ''
}
async function look(mine) {
  if (!document.hidden) {
    try {
      const res = await fetch(`/api/vms/${props.vm.id}/picture`)
      const blob = res.ok ? await res.blob() : null
      if (mine !== round) return
      if (blob) show(blob)
    } catch { /* the next round tries again */ }
  }
  if (mine === round) timer = setTimeout(look, picture.value ? EVERY : 2000, mine)
}
watch(() => on.value && props.live && onScreen.value, (yes) => {
  clearTimeout(timer)
  round++
  if (yes) look(round)
}, { immediate: true })
watch(on, (yes) => yes || show(null))
onBeforeUnmount(() => {
  clearTimeout(timer)
  round++
  show(null)
})

const connectItem = computed(() => ({ label: 'Connect', icon: 'window', disabled: !on.value, action: () => emit('open') }))
const more = computed(() => [
  { label: 'Edit', icon: 'edit', disabled: on.value || busy.value, action: () => emit('edit') },
  { label: 'Snapshots', icon: 'archive', disabled: on.value || busy.value, action: () => emit('snapshots') },
  { label: 'Export', icon: 'upload', disabled: on.value || busy.value || !!host.job?.running, action: () => exportVm(props.vm) },
  { label: 'Start from ISO', icon: 'play', disabled: on.value || busy.value, action: () => run(props.vm, 'start-iso') },
  { sep: true },
  ...moreActions(props.vm),
  { sep: true },
  { label: 'Delete', icon: 'trash', danger: true, disabled: on.value || busy.value, action: () => remove(props.vm) },
])
const mainItem = computed(() => ({ ...main.value, disabled: busy.value, action: () => run(props.vm, main.value.action) }))
</script>
<template>
  <article class="vm" @contextmenu="openContextMenu($event, [connectItem, mainItem, ...more])">
    <header class="vm-head">
      <span class="vm-screen" :class="{ on }" @click="on && emit('open')"><img v-if="picture" :src="picture" alt="" /><Icon v-else name="window" :size="20" /></span>
      <span class="vm-name">{{ vm.name }}</span>
      <span class="pill" :class="vm.state"><i></i>{{ STATES[vm.state] }}</span>
      <div class="vm-actions">
        <button class="btn primary" :disabled="!on" @click="emit('open')"><Icon name="window" :size="13" />Connect</button>
        <button class="btn main" :class="[main.cls, { busy }]" :disabled="busy" @click="run(vm, main.action)"><Icon :name="main.icon" :size="12" />{{ main.label }}</button>
        <ActionMenu :items="more" />
      </div>
    </header>
    <dl class="vm-stats">
      <div><dt>CPU</dt><dd>{{ on ? vm.load.toFixed(1) : 0 }}% <em>of {{ vm.cpus }} {{ vm.cpus === 1 ? 'CPU' : 'CPUs' }}</em></dd></div>
      <div><dt>Memory</dt><dd>{{ on && !vm.memoryUsed ? memory(vm.memory) : usage(vm.memoryUsed, vm.memory) }}</dd></div>
      <div><dt>Disk</dt><dd>{{ vm.disk ? usage(vm.diskUsed, vm.disk) : 'None' }}</dd></div>
      <div><dt>Network</dt><dd class="vm-net"><span><b class="up">↑</b>{{ rate(vm.up) }}</span><span><b class="down">↓</b>{{ rate(vm.down) }}</span></dd></div>
    </dl>
  </article>
</template>
<style scoped>
.vm { border: 1px solid var(--c-border); border-radius: var(--r-lg); background: rgba(20, 25, 38, .72); overflow: hidden; }
.vm-head { display: flex; align-items: center; gap: 12px; padding: 12px 16px 12px 12px; background: rgba(255, 255, 255, .035); }
.vm-screen { width: 96px; height: 60px; flex: none; display: grid; place-items: center; overflow: hidden; border: 1px solid var(--c-border); border-radius: 9px; background: #06080d; color: var(--c-text-3); }
.vm-screen.on { cursor: pointer; transition: border-color .12s ease; }
.vm-screen.on:hover { border-color: var(--c-border-strong); }
.vm-screen img { width: 100%; height: 100%; object-fit: contain; }
.vm-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 15px; font-weight: 600; }
.vm-actions { margin-left: auto; display: flex; align-items: center; gap: 7px; flex: none; }
.vm-actions .btn { height: 32px; padding: 0 13px; }
.vm-actions .main { width: 112px; }
.vm-actions :deep(.am-btn) { width: 34px; height: 32px; }
.vm-stats { display: grid; grid-template-columns: repeat(3, 1fr) 1.3fr; gap: 12px; padding: 12px 16px 13px; border-top: 1px solid var(--c-border); font-variant-numeric: tabular-nums; }
.vm-stats dt { font-size: 12px; color: var(--c-text-3); }
.vm-stats dd { margin-top: 4px; font-size: 13px; color: var(--c-text); white-space: nowrap; }
.vm-stats em { font-style: normal; font-size: 12px; color: var(--c-text-3); }
.vm-net { display: grid; grid-template-columns: 1fr 1fr; }
.vm-net b { margin-right: 5px; }
.vm-net .up { color: var(--c-accent-text); }
.vm-net .down { color: var(--c-success-text); }
.phone .vm { border: 0; border-radius: 18px; background: var(--ph-card); }
.phone .vm-head { flex-wrap: wrap; }
.phone .vm-screen { width: 84px; height: 53px; }
.phone .vm-actions { width: 100%; }
.phone .vm-actions .btn { flex: 1; width: auto; height: 40px; }
.phone .vm-actions :deep(.am-btn) { width: 44px; height: 40px; }
.phone .vm-stats { grid-template-columns: 1fr 1fr; }
</style>
