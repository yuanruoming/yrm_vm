<script setup>
import { ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import { memory } from '../lib/format'
import BaseModal from './BaseModal.vue'
import Icon from './Icon.vue'

const props = defineProps({ open: Boolean })
const emit = defineEmits(['close'])

const folders = ref([])
const path = ref('')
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
  path.value = error.value = ''
  load()
})

async function change(method, dir) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await apiFetch('/api/folders', { method, body: JSON.stringify({ path: dir }) })
    if (method === 'POST') path.value = ''
    await load()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <BaseModal :open="open" title="Folders" :width="480" form :error="error" @close="emit('close')" @submit="change('POST', path)">
    <ul class="fo-list">
      <li v-for="(f, i) in folders" :key="f.path">
        <Icon name="disk" :size="16" />
        <div class="fo-text"><b>{{ f.path }}</b><small :class="{ bad: !f.available }">{{ f.available ? `${memory(f.free)} free` : 'Folder unavailable' }}{{ f.used && i > 0 ? ', in use' : '' }}</small></div>
        <button v-if="i > 0" type="button" class="icon-btn" aria-label="Remove" :disabled="busy || f.used" @click="change('DELETE', f.path)"><Icon name="trash" :size="15" /></button>
      </li>
    </ul>
    <div class="fo-add">
      <input v-model="path" class="text-in" placeholder="/data/vm" aria-label="Folder" autocomplete="off" spellcheck="false" required />
      <button type="submit" class="btn" :class="{ busy }" :disabled="busy">Add Folder</button>
    </div>
    <template #footer><button type="button" class="btn" @click="emit('close')">Close</button></template>
  </BaseModal>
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
.fo-add { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 8px; }
.fo-add .btn { white-space: nowrap; }
</style>
