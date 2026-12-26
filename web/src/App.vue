<script setup>
import { onMounted, ref } from 'vue'
import ConfirmDialog from './components/ConfirmDialog.vue'
import EditVmDialog from './components/EditVmDialog.vue'
import ExportDialog from './components/ExportDialog.vue'
import Icon from './components/Icon.vue'
import ImportDialog from './components/ImportDialog.vue'
import LoginScreen from './components/LoginScreen.vue'
import MenuHost from './components/MenuHost.vue'
import NewVmDialog from './components/NewVmDialog.vue'
import ScreenView from './components/ScreenView.vue'
import SettingsDialog from './components/SettingsDialog.vue'
import SnapshotsDialog from './components/SnapshotsDialog.vue'
import ToastHost from './components/ToastHost.vue'
import VmCard from './components/VmCard.vue'
import { apiFetch, setCsrfToken, setUnauthorizedHandler } from './lib/api'
import { progress } from './lib/transfer'
import { cancelJob, host, start, stop } from './lib/vms'

const session = ref(null) // null until the first answer
const failed = ref(false)
const viewed = ref('')
const settings = ref(false)
const creating = ref(false)
const editing = ref(null)
const keeping = ref(null) // whose snapshots are shown
const exporting = ref(null)
const importing = ref(false)

async function load() {
  failed.value = false
  try {
    const s = await apiFetch('/api/bootstrap')
    session.value = s
    setCsrfToken(s.csrfToken)
    if (s.authenticated) start(s.build, signedOut)
  } catch {
    failed.value = true
  }
}
function signedOut() {
  stop()
  viewed.value = ''
  settings.value = false
  creating.value = false
  editing.value = null
  keeping.value = null
  exporting.value = null
  importing.value = false
  load()
}
setUnauthorizedHandler(signedOut)
onMounted(load)
function created(id) {
  creating.value = false
  viewed.value = id
}
const reload = () => location.reload()
</script>
<template>
  <div v-if="failed" class="center"><p>The panel cannot be reached</p><button class="btn primary" @click="load">Try Again</button></div>
  <LoginScreen v-else-if="session && !session.authenticated" :setup-required="session.setupRequired" title="YRM VM" @authenticated="load" />
  <template v-else-if="session">
    <main class="page">
      <header class="top">
        <img src="/favicon.svg" alt="" />
        <h1>YRM VM</h1>
        <button class="btn" :disabled="!host.loaded || host.offline || !!host.error || !!host.job?.running" @click="importing = true"><Icon name="pull" :size="14" />Import</button>
        <button class="btn primary" :disabled="!host.loaded || host.offline || !!host.error" @click="creating = true"><Icon name="plus" :size="14" />New VM</button>
        <button class="icon-btn" aria-label="Settings" @click="settings = true"><Icon name="settings" :size="17" /></button>
      </header>
      <p v-if="host.offline" class="note warn">No connection to the panel, trying again…</p>
      <p v-else-if="host.error" class="note bad">{{ host.error }}</p>
      <p v-else-if="host.updated" class="note"><span>A new version is ready</span><button class="btn small primary" @click="reload">Reload</button></p>
      <p v-if="host.job?.running" class="note job" :style="{ '--done': `${host.job.total ? (host.job.done / host.job.total) * 100 : 0}%` }"><span>{{ host.job.kind === 'export' ? 'Exporting' : 'Importing' }} {{ host.job.name }}</span><em>{{ progress(host.job) }}</em><button class="btn small" @click="cancelJob">Cancel</button></p>
      <div class="list" :class="{ stale: host.offline || host.error }">
        <VmCard v-for="vm in host.vms" :key="vm.id" :vm="vm" :live="!viewed" @open="viewed = vm.id" @edit="editing = vm" @snapshots="keeping = vm" @export="exporting = vm" />
        <p v-if="host.loaded && !host.error && !host.vms.length" class="empty">No virtual machines yet</p>
      </div>
    </main>
    <Transition name="screen"><ScreenView v-if="viewed" :id="viewed" :key="viewed" @close="viewed = ''" /></Transition>
    <NewVmDialog :open="creating" @close="creating = false" @created="created" />
    <EditVmDialog :vm="editing" @close="editing = null" />
    <SnapshotsDialog :vm="keeping" @close="keeping = null" />
    <ExportDialog :vm="exporting" @close="exporting = null" />
    <ImportDialog :open="importing" @close="importing = false" />
    <SettingsDialog :open="settings" :session="session" @close="settings = false" @signed-out="signedOut" />
  </template>
  <ConfirmDialog />
  <MenuHost />
  <ToastHost />
</template>
<style scoped>
.page { height: 100%; max-width: 1000px; margin: 0 auto; padding: 0 20px; display: flex; flex-direction: column; }
.top { flex: none; display: flex; align-items: center; gap: 11px; padding: 20px 2px 16px; }
.top img { width: 32px; height: 32px; }
.top h1 { flex: 1; font-size: 19px; font-weight: 600; white-space: nowrap; }
.list { flex: 1; min-height: 0; overflow-y: auto; display: flex; flex-direction: column; gap: 9px; padding-bottom: 20px; }
.list > * { flex: none; }
.list.stale { opacity: .5; pointer-events: none; }
.empty { margin: 90px auto; color: var(--c-text-3); font-size: 14px; }
.note { flex: none; display: flex; align-items: center; justify-content: space-between; min-height: 42px; margin-bottom: 10px; padding: 6px 8px 6px 15px; border-radius: var(--r-md); background: var(--c-accent-soft); font-size: var(--fs-md); }
.note.warn { background: rgba(245, 158, 11, .14); color: var(--c-warn-text); }
.note.bad { background: var(--c-danger-soft); color: var(--c-danger-text); }
.note.job { gap: 12px; background: linear-gradient(90deg, var(--c-accent-soft) var(--done), rgba(255, 255, 255, .05) var(--done)); }
.note.job span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.note.job em { font-style: normal; font-variant-numeric: tabular-nums; color: var(--c-text-2); }
.center { height: 100%; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 14px; }
.screen-enter-active, .screen-leave-active { transition: opacity .15s ease, transform .15s ease; }
.screen-enter-from, .screen-leave-to { opacity: 0; transform: scale(.97); }
.phone .page { padding: 0 12px; }
.phone .top { gap: 8px; }
.phone .top .btn { padding: 0 10px; }
</style>
