<script setup>
// Goes through the folders that exports can be kept in. With `files` it also shows exports.
import { computed, nextTick, onMounted, ref } from 'vue'
import { apiFetch } from '../lib/api'
import { memory } from '../lib/format'
import { above, nameOf } from '../lib/transfer'
import Icon from './Icon.vue'

const props = defineProps({ files: Boolean, disabled: Boolean })
const emit = defineEmits(['pick', 'error'])
const place = defineModel({ type: Object })

const LAST = 'yrm_vm_export_folder'
const search = ref('')
const naming = ref(false)
const name = ref('')
const nameInput = ref(null)
let asked = 0
let drives = [] // from the list at the top: above one of them is that list

async function show(path) {
  const mine = ++asked
  const p = await apiFetch(`/api/places?path=${encodeURIComponent(path)}`)
  if (mine !== asked) return
  if (!p.path) drives = p.folders
  place.value = p
  search.value = ''
  naming.value = false
  emit('error', '')
}
async function go(path) {
  try {
    await show(path)
  } catch (e) {
    emit('error', e.message)
  }
}
// The last folder may be gone.
onMounted(async () => {
  const last = place.value?.path ?? localStorage.getItem(LAST) ?? ''
  try {
    await show(last)
  } catch {
    go('')
  }
})
const back = () => go(drives.includes(place.value.path) ? '' : above(place.value.path))

const wanted = (path) => nameOf(path).toLowerCase().includes(search.value.trim().toLowerCase())
const folders = computed(() => (place.value?.folders || []).filter(wanted))
const files = computed(() => (props.files ? place.value?.files || [] : []).filter((f) => wanted(f.path)))

async function askName() {
  naming.value = true
  name.value = ''
  await nextTick()
  nameInput.value?.focus()
}
async function make() {
  if (!name.value.trim()) return
  try {
    const { path } = await apiFetch('/api/places', { method: 'POST', body: JSON.stringify({ path: place.value.path, name: name.value.trim() }) })
    await go(path)
  } catch (e) {
    emit('error', e.message)
  }
}
defineExpose({ remember: () => localStorage.setItem(LAST, place.value.path) })
</script>
<template>
  <div class="pp">
    <div class="pp-path">
      <button type="button" class="icon-btn" aria-label="Back" :disabled="disabled || !place || place.top" @click="back"><Icon name="back" :size="16" /></button>
      <span>{{ place?.path || 'Drives' }}</span>
      <em v-if="place?.path && !props.files">{{ memory(place.free) }} free</em>
      <button v-if="!props.files" type="button" class="btn small" :disabled="disabled || !place?.path" @click="askName"><Icon name="folder-plus" :size="13" />New Folder</button>
    </div>
    <input v-if="props.files" v-model="search" class="text-in" placeholder="Search…" aria-label="Search" autocomplete="off" spellcheck="false" />
    <div :key="place?.path" class="pp-list">
      <div v-if="naming" class="pp-new">
        <input ref="nameInput" v-model="name" class="text-in" placeholder="Folder name" aria-label="Folder name" maxlength="100" autocomplete="off" spellcheck="false" @keydown.enter.prevent="make" @keydown.esc.stop="naming = false" />
        <button type="button" class="btn small" @click="naming = false">Cancel</button>
        <button type="button" class="btn small primary" :disabled="!name.trim()" @click="make">Create</button>
      </div>
      <button v-for="f in folders" :key="f" type="button" class="pp-row" :disabled="disabled" @click="go(f)"><Icon :name="place.path ? 'folder' : 'disk'" :size="15" /><span>{{ place.path ? nameOf(f) : f }}</span><Icon name="forward" :size="14" /></button>
      <button v-for="f in files" :key="f.path" type="button" class="pp-row" :disabled="disabled" @click="emit('pick', f)"><Icon name="archive" :size="15" /><span>{{ nameOf(f.path) }}</span><em>{{ memory(f.size) }}</em></button>
      <template v-if="place && !naming && !folders.length && !files.length">
        <p v-if="!place.path">No drive is mounted into the panel. Add this to "volumes" in the compose file:<code>- /data:/data:rslave</code></p>
        <p v-else>{{ search ? 'Nothing found' : props.files ? 'No exports in here' : 'No folders in here' }}</p>
      </template>
    </div>
  </div>
</template>
<style scoped>
.pp { flex: 1; min-height: 0; display: flex; flex-direction: column; gap: 10px; }
.pp-path { display: flex; align-items: center; gap: 8px; min-height: 32px; font-size: 13px; }
.pp-path span { flex: 1; min-width: 0; overflow-wrap: anywhere; user-select: text; -webkit-user-select: text; }
.pp-path .icon-btn:disabled { opacity: .3; }
.pp em { font-style: normal; font-size: 12px; color: var(--c-text-3); white-space: nowrap; }
.pp-list { flex: 1; min-height: 0; overflow-y: auto; padding: 4px; border: 1px solid var(--c-border); border-radius: var(--r-md); }
.pp-list p { padding: 60px 20px 0; text-align: center; font-size: 13px; line-height: 1.6; color: var(--c-text-3); }
.pp-list code { display: block; margin-top: 6px; color: var(--c-text); user-select: text; -webkit-user-select: text; }
.pp-row { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 36px; padding: 0 10px; border: 0; border-radius: var(--r-sm); background: none; color: var(--c-text); font-size: 13px; text-align: left; cursor: pointer; }
.pp-row:hover { background: var(--c-hover); }
.pp-row span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pp-new { display: flex; align-items: center; gap: 6px; padding: 4px; }
.pp-new .text-in { flex: 1; min-width: 0; padding: 6px 9px; }
</style>
