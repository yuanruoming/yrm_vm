<script setup>
import { computed } from 'vue'
import { isOn, memory, STATES } from '../lib/format'
import { openContextMenu } from '../lib/menu'
import { host, mainAction, moreActions, run } from '../lib/vms'
import ActionMenu from './ActionMenu.vue'
import Icon from './Icon.vue'

const props = defineProps({ vm: Object })
const emit = defineEmits(['open'])
const main = computed(() => mainAction(props.vm))
const busy = computed(() => !!host.busy[props.vm.id])
const on = computed(() => isOn(props.vm))
const connectItem = computed(() => ({ label: 'Connect', icon: 'window', disabled: !on.value, action: () => emit('open') }))
const mainItem = computed(() => ({ ...main.value, disabled: busy.value, action: () => run(props.vm, main.value.action) }))
</script>
<template>
  <article class="vm" :class="{ on }" @click="on && emit('open')" @contextmenu="openContextMenu($event, [connectItem, mainItem, ...moreActions(vm)])">
    <span class="vm-icon"><Icon name="window" :size="18" /></span>
    <div class="vm-meta">
      <div class="vm-title"><span class="vm-name">{{ vm.name }}</span><span class="pill" :class="vm.state"><i></i>{{ STATES[vm.state] }}</span></div>
      <div class="vm-sub">{{ vm.cpus }} CPU · {{ memory(vm.memory) }} memory</div>
    </div>
    <span class="vm-load">{{ on ? `${vm.load.toFixed(1)}%` : '—' }}</span>
    <div class="vm-actions" @click.stop>
      <button class="btn primary" :disabled="!on" @click="emit('open')"><Icon name="window" :size="13" />Connect</button>
      <button class="btn main" :class="[main.cls, { busy }]" :disabled="busy" @click="run(vm, main.action)"><Icon :name="main.icon" :size="12" />{{ main.label }}</button>
      <ActionMenu :items="moreActions(vm)" />
    </div>
  </article>
</template>
<style scoped>
.vm { display: flex; align-items: center; gap: 14px; padding: 13px 16px; border: 1px solid var(--c-border); border-radius: var(--r-lg); background: rgba(20, 25, 38, .72); transition: background .12s ease; }
.vm.on { cursor: pointer; }
.vm:hover { background: rgba(32, 39, 56, .8); }
.vm-icon { width: 38px; height: 38px; flex: none; display: grid; place-items: center; border-radius: 11px; background: rgba(59, 130, 246, .14); color: var(--c-accent-text); }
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
.phone .vm-actions { width: 100%; }
.phone .vm-actions .btn { flex: 1; width: auto; height: 40px; }
.phone .vm-actions :deep(.am-btn) { width: 44px; height: 40px; }
</style>
