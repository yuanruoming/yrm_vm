<script setup>
// The value is "network:<name>", "bridge:<name>", "" or, for what the panel cannot change, "*".
import { computed } from 'vue'

const props = defineProps({ networks: { type: Array, default: () => [] }, current: { type: String, default: '' }, disabled: Boolean })
const value = defineModel({ type: String })
const KINDS = { nat: 'NAT', bridge: 'Bridge', isolated: 'Isolated' }

// What it has now stays in the list, even when it is typed in or was removed from the host.
const extra = computed(() => props.current && props.current !== '*' && !props.networks.some((n) => n.id === props.current) ? props.current : '')
// A bridge that libvirt knows is in the list; without one the name is typed in.
const typed = computed(() => !props.networks.some((n) => n.kind === 'bridge') && !extra.value.startsWith('bridge:'))
const choice = computed({
  get: () => (typed.value && value.value?.startsWith('bridge:') ? 'bridge:' : value.value),
  set: (v) => { value.value = v === 'bridge:' ? 'bridge:br0' : v },
})
const label = (id) => `${id.startsWith('bridge:') ? 'Bridge' : 'Network'} (${id.slice(id.indexOf(':') + 1)})`
</script>
<template>
  <div class="nf" :class="{ two: choice === 'bridge:' }">
    <label class="field"><span>Network</span>
      <select v-model="choice" class="text-in" :disabled="disabled || current === '*'">
        <option v-if="current === '*'" value="*">Custom</option>
        <option v-if="extra" :value="extra">{{ label(extra) }}</option>
        <option v-for="n in networks" :key="n.id" :value="n.id">{{ KINDS[n.kind] }} ({{ n.name }})</option>
        <option v-if="typed" value="bridge:">Bridge</option>
        <option value="">None</option>
      </select>
    </label>
    <label v-if="choice === 'bridge:'" class="field"><span>Bridge name</span><input class="text-in" :value="value.slice(7)" maxlength="15" autocomplete="off" spellcheck="false" @input="value = `bridge:${$event.target.value.trim()}`" /></label>
  </div>
</template>
<style scoped>
.nf { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.nf.two { grid-template-columns: 1fr 1fr; }
</style>
