<script setup>
// Opens the folders of the host one by one and adds the chosen one to the list for disks.
import { ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import BaseModal from './BaseModal.vue'
import Icon from './Icon.vue'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close', 'added'])

const dir = ref('/')
const list = ref(null)
const error = ref('')
const command = ref('')
const busy = ref(false)
let asked = 0

async function show(to) {
  const mine = ++asked
  error.value = command.value = ''
  try {
    const { folders } = await apiFetch(`/api/browse?path=${encodeURIComponent(to)}`)
    if (mine !== asked) return
    dir.value = to
    list.value = folders
  } catch (e) {
    if (mine === asked) error.value = e.message
  }
}
watch(() => props.open, (open) => {
  if (!open) return
  dir.value = '/'
  list.value = null
  show('/')
})
const into = (name) => show(`${dir.value === '/' ? '' : dir.value}/${name}`)
const back = () => show(dir.value.replace(/\/[^/]*$/, '') || '/')

async function add() {
  if (busy.value || dir.value === '/') return
  busy.value = true
  error.value = command.value = ''
  try {
    await apiFetch('/api/folders', { method: 'POST', body: JSON.stringify({ path: dir.value }) })
    emit('added', dir.value)
  } catch (e) {
    command.value = e.data?.command || ''
    error.value = command.value ? `Virtual machines cannot reach ${e.data.folder}. Run this on the host, then add it again:` : e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <BaseModal :open="open" title="Add Folder" :width="480" @close="busy || emit('close')">
    <div class="fp-path">
      <button type="button" class="icon-btn" aria-label="Back" :disabled="dir === '/' || busy" @click="back"><Icon name="back" :size="16" /></button>
      <span>{{ dir }}</span>
    </div>
    <div :key="dir" class="fp-list">
      <button v-for="name in list" :key="name" type="button" class="fp-row" :disabled="busy" @click="into(name)"><Icon name="folder" :size="15" /><span>{{ name }}</span><Icon name="forward" :size="14" /></button>
      <p v-if="list && !list.length">No folders in here</p>
    </div>
    <div class="fp-note">
      <p>{{ error }}</p>
      <input v-if="command" class="text-in" readonly :value="command" aria-label="Command" @focus="$event.target.select()" />
    </div>
    <template #footer>
      <button type="button" class="btn" :disabled="busy" @click="emit('close')">Cancel</button>
      <button type="button" class="btn primary" :class="{ busy }" :disabled="busy || dir === '/'" @click="add">Add This Folder</button>
    </template>
  </BaseModal>
</template>
<style scoped>
.fp-path { display: flex; align-items: center; gap: 8px; font-size: 13px; }
.fp-path span { min-width: 0; overflow-wrap: anywhere; }
.fp-path .icon-btn:disabled { opacity: .3; }
.fp-list { height: 220px; flex: none; overflow-y: auto; padding: 4px; border: 1px solid var(--c-border); border-radius: var(--r-md); }
.fp-list p { padding: 90px 0; text-align: center; font-size: 13px; color: var(--c-text-3); }
.fp-row { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 36px; padding: 0 10px; border: 0; border-radius: var(--r-sm); background: none; color: var(--c-text); font-size: 13px; text-align: left; cursor: pointer; }
.fp-row:hover { background: var(--c-hover); }
.fp-row span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fp-note { height: 80px; flex: none; display: flex; flex-direction: column; gap: 6px; font-size: var(--fs-sm); line-height: 1.4; color: var(--c-danger-text); overflow-wrap: anywhere; }
.fp-note p { user-select: text; -webkit-user-select: text; }
.fp-note .text-in { padding: 6px 9px; font-family: ui-monospace, Consolas, monospace; font-size: 12px; }
</style>
