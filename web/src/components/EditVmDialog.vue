<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import { confirmDialog } from '../lib/confirm'
import { asked, inGB, problem, removed, rowOf, toBytes } from '../lib/disks'
import { memory } from '../lib/format'
import { toast } from '../lib/toast'
import BaseModal from './BaseModal.vue'
import Icon from './Icon.vue'
import NetworkField from './NetworkField.vue'
import VmTabs from './VmTabs.vue'

const props = defineProps({ vm: Object }) // null: closed
const emit = defineEmits(['close'])

const now = ref(null)
const options = ref(null)
const empty = () => ({ cpus: '', memory: '', iso: '', network: '', autostart: false, rows: [] })
const form = reactive(empty())
const tab = ref('system')
const error = ref('')
const busy = ref(false)
const loading = ref(false)

async function load() {
  const { id } = props.vm
  loading.value = true
  try {
    const [o, c] = await Promise.all([apiFetch('/api/options'), now.value || apiFetch(`/api/vms/${id}/config`)])
    if (props.vm?.id !== id) return
    options.value = o
    error.value = o.isoError ? o.isoError.charAt(0).toUpperCase() + o.isoError.slice(1) : ''
    if (now.value) return
    now.value = c
    Object.assign(form, { cpus: c.cpus, memory: inGB(c.memory), iso: c.iso, network: c.network, autostart: c.autostart, rows: c.disks.map(rowOf) })
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}
watch(() => props.vm?.id, (id) => {
  if (!id) return
  now.value = options.value = null
  Object.assign(form, empty())
  tab.value = 'system'
  error.value = ''
  load()
})

async function reloadFolders(done) {
  try {
    options.value.folders = (await apiFetch('/api/folders')).folders
    done()
  } catch (e) {
    error.value = e.message
  }
}

// The current ISO stays in the list when it is elsewhere or was deleted.
const elsewhere = computed(() => now.value?.iso && !options.value?.isos.some((i) => i.name === now.value.iso))

async function save() {
  if (busy.value) return
  error.value = ''
  const wrong = problem(form.rows, options.value?.folders || [])
  if (wrong || !(form.cpus >= 1) || !(form.memory > 0)) {
    tab.value = wrong ? 'storage' : 'system'
    error.value = wrong || 'Enter the CPUs and the memory'
    return
  }
  const gone = removed(now.value.disks, form.rows)
  if (gone.length && !(await confirmDialog({
    title: gone.length > 1 ? 'Delete disks?' : 'Delete disk?',
    message: gone.join('\n'),
    confirmText: 'Delete',
    danger: true,
  }))) return
  busy.value = true
  const { id, name } = props.vm
  try {
    await apiFetch(`/api/vms/${id}/config`, {
      method: 'PUT',
      body: JSON.stringify({ cpus: form.cpus, memory: toBytes(form.memory, now.value.memory), disks: asked(form.rows), delete: gone, iso: form.iso, network: form.network, autostart: form.autostart }),
    })
    toast.success(`${name} saved`, { name })
    emit('close')
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <BaseModal :open="!!vm" :title="`Edit ${vm?.name || ''}`" :width="600" form :error="error" @close="busy || emit('close')" @submit="save">
    <VmTabs v-model:tab="tab" v-model:rows="form.rows" :folders="options?.folders" :ready="!!now" :height="280" @folders="reloadFolders">
      <div class="field">
        <label for="ev-iso">ISO</label>
        <div class="ev-iso">
          <select id="ev-iso" v-model="form.iso" class="text-in" :disabled="!now">
            <option value="">{{ now ? 'None' : '' }}</option>
            <option v-if="elsewhere" :value="now.iso">{{ now.isoName }}</option>
            <option v-for="i in options?.isos" :key="i.name" :value="i.name">{{ i.name }} ({{ memory(i.size) }})</option>
          </select>
          <button type="button" class="btn" aria-label="Refresh" :disabled="loading" @click="load"><Icon name="restart" :size="14" /></button>
        </div>
      </div>
      <div class="ev-row">
        <label class="field"><span>CPUs</span><input v-model.number="form.cpus" class="text-in" type="number" min="1" :max="options?.cpus" step="1" required :disabled="!now" /><em>{{ options ? `${options.cpus} on the host` : '' }}</em></label>
        <label class="field"><span>Memory (GB)</span><input v-model.number="form.memory" class="text-in" type="number" min="0.12" step="any" required :disabled="!now" /><em>{{ options ? `${memory(options.memoryFree)} free` : '' }}</em></label>
      </div>
      <NetworkField v-model="form.network" :networks="options?.networks" :current="now?.network" :disabled="!now" />
      <label class="check ev-auto"><input v-model="form.autostart" type="checkbox" :disabled="!now" />Start with the host</label>
    </VmTabs>
    <template #footer>
      <button type="button" class="btn" :disabled="busy" @click="emit('close')">Cancel</button>
      <button type="submit" class="btn primary" :class="{ busy }" :disabled="busy || !now">Save</button>
    </template>
  </BaseModal>
</template>
<style scoped>
.ev-iso { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; }
.ev-row { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.ev-auto { align-self: flex-start; }
.field em { min-height: 15px; font-size: var(--fs-xs); }
</style>
