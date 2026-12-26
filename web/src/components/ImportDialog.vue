<script setup>
import { computed, ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import { memory } from '../lib/format'
import { host } from '../lib/vms'
import BaseModal from './BaseModal.vue'
import Icon from './Icon.vue'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close'])
const files = ref(null)
const search = ref('')
const file = ref('')
const found = ref(null) // what is in the file
const name = ref('')
const error = ref('')
const busy = ref(false)

watch(() => props.open, async (open) => {
  if (!open) return
  files.value = found.value = null
  search.value = error.value = ''
  try {
    files.value = (await apiFetch('/api/exports')).files
  } catch (e) {
    error.value = e.message
  }
})
const shown = computed(() => (files.value || []).filter((f) => f.name.toLowerCase().includes(search.value.trim().toLowerCase())))

async function pick(f) {
  busy.value = true
  error.value = ''
  try {
    const p = await apiFetch(`/api/import?file=${encodeURIComponent(f.name)}`)
    file.value = f.name
    name.value = p.name
    found.value = p
  } catch (e) {
    error.value = `${f.name}: ${e.message}`
  } finally {
    busy.value = false
  }
}
function back() {
  found.value = null
  error.value = ''
}
const problem = computed(() => {
  if (!found.value) return ''
  if (found.value.need > found.value.free) return `It needs ${memory(found.value.need)}, only ${memory(found.value.free)} free`
  if (host.vms.some((vm) => vm.name === name.value.trim())) return 'There already is a virtual machine with this name'
  return ''
})
async function submit() {
  if (busy.value || !found.value || !name.value.trim() || problem.value) return
  busy.value = true
  error.value = ''
  try {
    await apiFetch('/api/import', { method: 'POST', body: JSON.stringify({ file: file.value, name: name.value.trim() }) })
    emit('close')
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <BaseModal :open="open" title="Import" :width="520" form :error="error || problem" @close="busy || emit('close')" @submit="submit">
    <div class="im-body">
      <template v-if="!found">
        <input v-model="search" class="text-in" placeholder="Search…" aria-label="Search" autocomplete="off" spellcheck="false" @keydown.enter.prevent />
        <div class="im-list">
          <button v-for="f in shown" :key="f.name" type="button" class="im-row" :disabled="busy" @click="pick(f)"><Icon name="archive" :size="15" /><span>{{ f.name }}</span><em>{{ memory(f.size) }}</em></button>
          <p v-if="files && !shown.length">{{ files.length ? 'Nothing found' : 'The folder data/exports is empty' }}</p>
        </div>
      </template>
      <template v-else>
        <div class="im-file"><button type="button" class="icon-btn" aria-label="Back" :disabled="busy" @click="back"><Icon name="back" :size="16" /></button><span>{{ file }}</span></div>
        <label class="field"><span>Name</span><input v-model="name" class="text-in" maxlength="50" autocomplete="off" spellcheck="false" @input="error = ''" /></label>
        <dl>
          <dt>CPUs</dt><dd>{{ found.cpus }}</dd>
          <dt>Memory</dt><dd>{{ memory(found.memory) }}</dd>
          <dt>Disks</dt><dd>{{ found.disks.map(memory).join(', ') }}</dd>
          <dt>Snapshots</dt><dd>{{ found.snapshots }}</dd>
          <dt>Needs</dt><dd>{{ memory(found.need) }} ({{ memory(found.free) }} free)</dd>
        </dl>
      </template>
    </div>
    <template #footer>
      <button type="button" class="btn" :disabled="busy" @click="emit('close')">Cancel</button>
      <button type="submit" class="btn primary" :class="{ busy: busy && found }" :disabled="busy || !found || !name.trim() || !!problem">Import</button>
    </template>
  </BaseModal>
</template>
<style scoped>
.im-body { height: 300px; flex: none; display: flex; flex-direction: column; gap: 12px; }
.im-list { flex: 1; min-height: 0; overflow-y: auto; padding: 4px; border: 1px solid var(--c-border); border-radius: var(--r-md); }
.im-list p { padding-top: 90px; text-align: center; font-size: 13px; color: var(--c-text-3); }
.im-row { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 36px; padding: 0 10px; border: 0; border-radius: var(--r-sm); background: none; color: var(--c-text); font-size: 13px; text-align: left; cursor: pointer; }
.im-row:hover { background: var(--c-hover); }
.im-row span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.im-row em { font-style: normal; font-size: 12px; color: var(--c-text-3); white-space: nowrap; }
.im-file { display: flex; align-items: center; gap: 8px; min-height: 32px; font-size: 13px; }
.im-file span { min-width: 0; overflow-wrap: anywhere; }
dl { display: grid; grid-template-columns: 90px minmax(0, 1fr); gap: 8px 12px; font-size: 13px; }
dt { color: var(--c-text-3); }
dd { margin: 0; overflow-wrap: anywhere; }
</style>
