<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import { memory } from '../lib/format'
import { toast } from '../lib/toast'
import { appears } from '../lib/vms'
import BaseModal from './BaseModal.vue'
import Icon from './Icon.vue'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close', 'created'])
const GB = 2 ** 30
const KINDS = { nat: 'NAT', bridge: 'Bridge', isolated: 'Isolated' }

const options = ref(null)
const form = reactive({ name: '', iso: '', cpus: 2, memory: 2, disk: 20, network: '', bridge: 'br0' })
const error = ref('')
const busy = ref(false)
const loading = ref(false)

async function load() {
  loading.value = true
  try {
    const o = await apiFetch('/api/options')
    const first = !options.value
    options.value = o
    error.value = o.isoError ? o.isoError.charAt(0).toUpperCase() + o.isoError.slice(1) : ''
    if (!o.isos.some((i) => i.name === form.iso)) form.iso = o.isos[0]?.name || ''
    if (first) {
      form.cpus = Math.min(2, o.cpus)
      form.memory = o.memory >= 4 * GB ? 2 : 1
      form.disk = Math.max(1, Math.min(20, Math.floor(o.diskFree / GB)))
      form.network = o.networks[0]?.id || ''
    }
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}
watch(() => props.open, (open) => {
  if (!open) return
  options.value = null
  Object.assign(form, { name: '', iso: '' })
  error.value = ''
  load()
})

const free = computed(() => {
  const o = options.value
  return o ? { memory: `${memory(o.memoryFree)} free`, disk: `${memory(o.diskFree)} free`, cpus: `${o.cpus} on the host` } : {}
})

async function create() {
  if (busy.value) return
  error.value = ''
  busy.value = true
  const name = form.name.trim()
  try {
    const { id } = await apiFetch('/api/vms', {
      method: 'POST',
      body: JSON.stringify({ name, iso: form.iso, cpus: form.cpus, memory: Math.round(form.memory * GB), disk: Math.round(form.disk * GB), network: form.network === 'bridge' ? `bridge:${form.bridge.trim()}` : form.network }),
    })
    await appears(id)
    toast.success(`${name} created`, { name })
    emit('created', id)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <BaseModal :open="open" title="New VM" :width="480" form :error="error" @close="busy || emit('close')" @submit="create">
    <label class="field"><span>Name</span><input v-model="form.name" class="text-in" maxlength="50" autocomplete="off" spellcheck="false" required /></label>
    <div class="field">
      <label for="nv-iso">ISO</label>
      <div class="nv-iso">
        <select id="nv-iso" v-model="form.iso" class="text-in" required :disabled="!options?.isos.length">
          <option v-if="!options?.isos.length" value="">{{ options ? 'The iso folder is empty' : '' }}</option>
          <option v-for="i in options?.isos" :key="i.name" :value="i.name">{{ i.name }} ({{ memory(i.size) }})</option>
        </select>
        <button type="button" class="btn" aria-label="Refresh" :class="{ busy: loading }" :disabled="loading" @click="load"><Icon name="restart" :size="14" /></button>
      </div>
    </div>
    <div class="nv-row three">
      <label class="field"><span>CPUs</span><input v-model.number="form.cpus" class="text-in" type="number" min="1" :max="options?.cpus" step="1" required /><em>{{ free.cpus }}</em></label>
      <label class="field"><span>Memory (GB)</span><input v-model.number="form.memory" class="text-in" type="number" min="0.25" step="0.25" required /><em>{{ free.memory }}</em></label>
      <label class="field"><span>Disk (GB)</span><input v-model.number="form.disk" class="text-in" type="number" min="1" step="1" required /><em>{{ free.disk }}</em></label>
    </div>
    <div class="nv-row">
      <label class="field"><span>Network</span>
        <select v-model="form.network" class="text-in">
          <option v-for="n in options?.networks" :key="n.id" :value="n.id">{{ KINDS[n.kind] }} ({{ n.name }})</option>
          <option value="bridge">Bridge</option>
          <option value="">None</option>
        </select>
      </label>
      <label class="field"><span>Bridge name</span><input v-model="form.bridge" class="text-in" maxlength="15" autocomplete="off" spellcheck="false" :disabled="form.network !== 'bridge'" required /></label>
    </div>
    <template #footer>
      <button type="button" class="btn" :disabled="busy" @click="emit('close')">Cancel</button>
      <button type="submit" class="btn primary" :class="{ busy }" :disabled="busy || !form.iso">Create</button>
    </template>
  </BaseModal>
</template>
<style scoped>
.nv-row { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.nv-iso { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; }
.nv-row.three { grid-template-columns: 1fr 1fr 1fr; }
.field em { min-height: 15px; font-size: var(--fs-xs); }
</style>
