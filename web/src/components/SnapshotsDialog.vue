<script setup>
import { ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import { confirmDialog } from '../lib/confirm'
import { dateTime } from '../lib/format'
import { toast } from '../lib/toast'
import { host } from '../lib/vms'
import ActionMenu from './ActionMenu.vue'
import BaseModal from './BaseModal.vue'

const props = defineProps({ vm: Object }) // null: closed
const emit = defineEmits(['close'])

const list = ref(null) // null until the first answer
const name = ref('')
const error = ref('')
const busy = ref('') // 'create', or the name of the snapshot that is worked on

async function load() {
  const { id } = props.vm
  try {
    const { snapshots } = await apiFetch(`/api/vms/${id}/snapshots`)
    if (props.vm?.id === id) list.value = snapshots
  } catch (e) {
    if (props.vm?.id === id) error.value = e.message
  }
}
watch(() => props.vm?.id, (id) => {
  if (!id) return
  list.value = null
  error.value = ''
  name.value = dateTime(new Date())
  load()
})

async function change(what, path, method, snapshot) {
  const { id } = props.vm
  if (busy.value || host.busy[id]) return false
  error.value = ''
  busy.value = what
  host.busy[id] = 'snapshot' // it must not be started meanwhile
  try {
    await apiFetch(`/api/vms/${id}/snapshots${path}`, { method, body: JSON.stringify({ name: snapshot }) })
    return true
  } catch (e) {
    error.value = e.message
    return false
  } finally {
    busy.value = ''
    delete host.busy[id]
  }
}

async function create() {
  if (!(await change('create', '', 'POST', name.value.trim()))) return
  name.value = dateTime(new Date())
  load()
}

async function restore(s) {
  const vm = props.vm.name
  if (!(await confirmDialog({
    title: `Restore "${s.name}"?`,
    message: `Everything in ${vm} since then is lost, including new files. Copy out what you still need first.\n\nIts CPUs, memory, disk size and ISO go back as well.`,
    confirmText: 'Restore',
    danger: true,
  }))) return
  if (!(await change(s.name, '/restore', 'POST', s.name))) return
  toast.success(`${vm} is back at "${s.name}"`, { name: vm })
  emit('close')
}

async function remove(s) {
  if (!(await confirmDialog({
    title: `Delete "${s.name}"?`,
    message: `You can no longer go back to it. ${props.vm.name} stays as it is now.`,
    confirmText: 'Delete',
    danger: true,
  }))) return
  if (await change(s.name, '', 'DELETE', s.name)) load()
}
</script>
<template>
  <BaseModal :open="!!vm" :title="`Snapshots of ${vm?.name || ''}`" :width="480" form :error="error" @close="busy || emit('close')" @submit="create">
    <div class="field">
      <label for="sn-name">New snapshot</label>
      <div class="sn-new">
        <input id="sn-name" v-model="name" class="text-in" maxlength="50" required autocomplete="off" spellcheck="false" />
        <button type="submit" class="btn primary" :class="{ busy: busy === 'create' }" :disabled="!!busy || !list">Create</button>
      </div>
    </div>
    <ul class="sn-list">
      <li v-for="s in list" :key="s.name">
        <div class="sn-text"><b>{{ s.name }}</b><em>{{ dateTime(new Date(s.created * 1000)) }}</em></div>
        <button type="button" class="btn" :class="{ busy: busy === s.name }" :disabled="!!busy" @click="restore(s)">Restore</button>
        <ActionMenu :items="[{ label: 'Delete', icon: 'trash', danger: true, disabled: !!busy, action: () => remove(s) }]" />
      </li>
      <li v-if="list && !list.length" class="sn-empty">No snapshots yet</li>
    </ul>
    <template #footer>
      <button type="button" class="btn" :disabled="!!busy" @click="emit('close')">Close</button>
    </template>
  </BaseModal>
</template>
<style scoped>
.sn-new { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; }
.sn-list { height: 232px; flex: none; overflow-y: auto; margin: 0; padding: 0; list-style: none; border: 1px solid var(--c-border); border-radius: var(--r-md); }
.sn-list li { display: flex; align-items: center; gap: 8px; min-height: 58px; padding: 8px 10px 8px 14px; border-bottom: 1px solid var(--c-border); }
.sn-text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.sn-text b { font-size: 13px; font-weight: 600; overflow-wrap: anywhere; }
.sn-text em { font-style: normal; font-size: 12px; color: var(--c-text-3); }
.sn-list .sn-empty { height: 100%; justify-content: center; border: 0; font-size: 13px; color: var(--c-text-3); }
</style>
