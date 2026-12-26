<script setup>
// The two tabs of New VM and Edit: System is the slot, Storage the list of disks.
import { computed, nextTick, ref } from 'vue'
import { folderName, newRow } from '../lib/disks'
import { memory } from '../lib/format'
import FolderPicker from './FolderPicker.vue'
import Icon from './Icon.vue'

const props = defineProps({ folders: { type: Array, default: () => [] }, ready: Boolean, height: Number })
const tab = defineModel('tab', { type: String })
const rows = defineModel('rows', { type: Array })
// Reads the folders again.
const emit = defineEmits(['folders'])
const MAX = 20

const list = ref(null)
const usable = computed(() => props.folders.filter((f) => f.available))
async function add() {
  rows.value.push(newRow(usable.value.length === 1 ? usable.value[0].path : '', 20))
  await nextTick()
  list.value.scrollTop = list.value.scrollHeight
}

const ADD = '+'
const picking = ref(null) // the row a folder is added for
function choose(row, e) {
  if (e.target.value !== ADD) return (row.folder = e.target.value)
  e.target.value = row.folder
  picking.value = row
}
function added(path) {
  const row = picking.value
  picking.value = null
  emit('folders', () => { row.folder = path })
}
</script>
<template>
  <div class="vt-bar">
    <div class="seg">
      <button type="button" :class="{ on: tab === 'system' }" @click="tab = 'system'">System</button>
      <button type="button" :class="{ on: tab === 'storage' }" @click="tab = 'storage'">Storage</button>
    </div>
    <button v-if="tab === 'storage'" type="button" class="btn small" :disabled="!ready || !usable.length || rows.length >= MAX" @click="add"><Icon name="plus" :size="12" />Add Disk</button>
  </div>
  <div class="vt-body" :style="{ height: `${height}px` }">
    <template v-if="tab === 'system'"><slot /></template>
    <div v-else ref="list" class="vt-disks">
      <div v-for="(row, i) in rows" :key="row.key" class="vt-disk">
        <span>Disk {{ i + 1 }}</span>
        <div v-if="row.old" class="vt-path" :class="{ bad: row.old.missing }">{{ folderName(row.old.folder) }}<small v-if="row.old.missing">{{ folders.some((f) => f.path === row.old.folder && f.available) ? 'File missing' : 'Folder unavailable' }}</small></div>
        <select v-else :value="row.folder" class="text-in" :aria-label="`Folder of disk ${i + 1}`" @change="choose(row, $event)">
          <option v-if="!row.folder" value="" disabled>Choose a folder</option>
          <option v-for="f in usable" :key="f.path" :value="f.path">{{ folderName(f.path) }} ({{ memory(f.free) }} free)</option>
          <option :value="ADD">Add Folder…</option>
        </select>
        <input v-model.number="row.size" class="text-in" type="number" step="any" :disabled="!!row.old && (row.old.missing || row.old.fixed)" :aria-label="`Size of disk ${i + 1}`" />
        <span>GB</span>
        <button v-if="i > 0 && !row.old?.fixed" type="button" class="icon-btn" aria-label="Delete" @click="rows.splice(i, 1)"><Icon name="trash" :size="15" /></button>
      </div>
    </div>
  </div>
  <FolderPicker :open="!!picking" @close="picking = null" @added="added" />
</template>
<style scoped>
.vt-bar { flex: none; display: flex; align-items: center; justify-content: space-between; min-height: 34px; }
.vt-body { flex: 0 1 auto; min-height: 0; display: flex; flex-direction: column; gap: 12px; overflow-y: auto; }
.vt-disks { flex: 1; min-height: 0; overflow-y: auto; scrollbar-gutter: stable; }
.vt-disk { display: grid; grid-template-columns: 48px minmax(0, 1fr) 84px 20px 28px; align-items: center; gap: 10px; min-height: 46px; font-size: 13px; color: var(--c-text-2); }
.vt-disk + .vt-disk { border-top: 1px solid var(--c-border); }
.vt-disk .text-in { padding: 6px 9px; font-size: var(--fs-sm); }
.vt-path { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--fs-sm); }
.vt-path small { margin-left: 8px; color: var(--c-danger-text); }
.phone .vt-disk { grid-template-columns: 48px minmax(0, 1fr) 64px 20px 28px; gap: 6px; }
</style>
