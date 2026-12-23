<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { isOn, memory, STATES } from '../lib/format'
import { openContextMenu } from '../lib/menu'
import { onScreen } from '../lib/phone'
import { host, mainAction, moreActions, remove, run } from '../lib/vms'
import ActionMenu from './ActionMenu.vue'
import Icon from './Icon.vue'

const props = defineProps({ vm: Object, live: Boolean })
const emit = defineEmits(['open'])
const main = computed(() => mainAction(props.vm))
const busy = computed(() => !!host.busy[props.vm.id])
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
const more = computed(() => [...moreActions(props.vm), { sep: true }, { label: 'Delete', icon: 'trash', danger: true, disabled: on.value || busy.value, action: () => remove(props.vm) }])
const mainItem = computed(() => ({ ...main.value, disabled: busy.value, action: () => run(props.vm, main.value.action) }))
</script>
<template>
  <article class="vm" :class="{ on }" @click="on && emit('open')" @contextmenu="openContextMenu($event, [connectItem, mainItem, ...more])">
    <span class="vm-screen"><img v-if="picture" :src="picture" alt="" /><Icon v-else name="window" :size="20" /></span>
    <div class="vm-meta">
      <div class="vm-title"><span class="vm-name">{{ vm.name }}</span><span class="pill" :class="vm.state"><i></i>{{ STATES[vm.state] }}</span></div>
      <div class="vm-sub">{{ vm.cpus }} CPU · {{ memory(vm.memory) }} memory</div>
    </div>
    <span class="vm-load">{{ on ? `${vm.load.toFixed(1)}%` : '—' }}</span>
    <div class="vm-actions" @click.stop>
      <button class="btn primary" :disabled="!on" @click="emit('open')"><Icon name="window" :size="13" />Connect</button>
      <button class="btn main" :class="[main.cls, { busy }]" :disabled="busy" @click="run(vm, main.action)"><Icon :name="main.icon" :size="12" />{{ main.label }}</button>
      <ActionMenu :items="more" />
    </div>
  </article>
</template>
<style scoped>
.vm { display: flex; align-items: center; gap: 14px; padding: 12px 16px 12px 12px; border: 1px solid var(--c-border); border-radius: var(--r-lg); background: rgba(20, 25, 38, .72); transition: background .12s ease; }
.vm.on { cursor: pointer; }
.vm:hover { background: rgba(32, 39, 56, .8); }
.vm-screen { width: 112px; height: 70px; flex: none; display: grid; place-items: center; overflow: hidden; border: 1px solid var(--c-border); border-radius: 9px; background: #06080d; color: var(--c-text-3); }
.vm-screen img { width: 100%; height: 100%; object-fit: contain; }
.vm-meta { flex: 1; min-width: 0; }
.vm-title { display: flex; align-items: center; gap: 8px; }
.vm-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; font-weight: 500; }
.vm-sub { margin-top: 3px; font-size: 12px; color: var(--c-text-3); }
.vm-load { width: 56px; flex: none; text-align: right; font-size: 12.5px; color: var(--c-text-2); font-variant-numeric: tabular-nums; }
.vm-actions { display: flex; align-items: center; gap: 7px; flex: none; }
.vm-actions .btn { height: 32px; padding: 0 13px; }
.vm-actions .main { width: 112px; }
.vm-actions :deep(.am-btn) { width: 34px; height: 32px; }
.phone .vm { flex-wrap: wrap; gap: 12px; padding: 14px; border: 0; border-radius: 18px; background: var(--ph-card); }
.phone .vm-screen { width: 84px; height: 53px; }
.phone .vm-load { width: auto; }
.phone .vm-actions { width: 100%; }
.phone .vm-actions .btn { flex: 1; width: auto; height: 40px; }
.phone .vm-actions :deep(.am-btn) { width: 44px; height: 40px; }
</style>
