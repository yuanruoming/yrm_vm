<script setup>
import { ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import { folderName } from '../lib/disks'
import { memory } from '../lib/format'
import BaseModal from './BaseModal.vue'
import FolderPicker from './FolderPicker.vue'
import Icon from './Icon.vue'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close'])

const folders = ref([])
const picking = ref(false)
const error = ref('')
const busy = ref(false)

async function load() {
  try {
    folders.value = (await apiFetch('/api/folders')).folders
  } catch (e) {
    error.value = e.message
  }
}
watch(() => props.open, (open) => {
  if (!open) return
  folders.value = []
  error.value = ''
  load()
})

async function remove(path) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await apiFetch('/api/folders', { method: 'DELETE', body: JSON.stringify({ path }) })
    await load()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
function added() {
  picking.value = false
  error.value = ''
  load()
}
</script>
<template>
  <BaseModal :open="open" title="Folders" :width="480" :error="error" @close="emit('close')">
    <ul class="fo-list">
      <li v-for="(f, i) in folders" :key="f.path">
        <Icon name="disk" :size="16" />
        <div class="fo-text"><b>{{ folderName(f.path) }}</b><small :class="{ bad: !f.available }">{{ f.available ? `${memory(f.free)} free` : 'Folder unavailable' }}{{ f.used && i > 0 ? ', in use' : '' }}</small></div>
        <button v-if="i > 0" type="button" class="icon-btn" aria-label="Remove" :disabled="busy || f.used" @click="remove(f.path)"><Icon name="trash" :size="15" /></button>
      </li>
    </ul>
    <template #footer>
      <button type="button" class="btn" @click="picking = true"><Icon name="plus" :size="13" />Add Folder</button>
      <button type="button" class="btn" @click="emit('close')">Close</button>
    </template>
  </BaseModal>
  <FolderPicker :open="picking" @close="picking = false" @added="added" />
</template>
<style scoped>
.fo-list { height: 190px; flex: none; overflow-y: auto; margin: 0; padding: 2px 12px; list-style: none; border: 1px solid var(--c-border); border-radius: var(--r-md); }
.fo-list li { display: flex; align-items: center; gap: 12px; min-height: 54px; }
.fo-list li + li { border-top: 1px solid var(--c-border); }
.fo-text { flex: 1; min-width: 0; }
.fo-text b { display: block; font-size: 13px; font-weight: 600; overflow-wrap: anywhere; }
.fo-text small { display: block; margin-top: 3px; font-size: 12px; color: var(--c-text-3); }
.fo-text .bad { color: var(--c-danger-text); }
.fo-list .icon-btn:disabled { opacity: .3; }
</style>
