import { reactive, watch } from 'vue'
import { apiFetch } from './api'
import { confirmDialog } from './confirm'
import { isOn } from './format'
import { onScreen } from './phone'
import { toast } from './toast'
import { progress, reporter, result } from './transfer'

export const host = reactive({
  vms: [],
  error: '', // libvirt cannot be reached
  libvirt: '',
  loaded: false,
  offline: false, // the panel cannot be reached
  updated: false, // the server runs a newer build than this page
  job: null, // the last export or import
  busy: {}, // id → action under way
})

// The last export or import, as one toast from the start to the result.
let jobToast = 0
let report = () => {}
const newReporter = () => reporter((job) => {
  const { kind, text } = result(job)
  toast[kind](text, { replace: jobToast, duration: kind === 'error' ? 10000 : undefined })
  jobToast = 0
}, (stopped) => {
  const old = localStorage.getItem('yrm_vm_stopped_job') === String(stopped)
  localStorage.setItem('yrm_vm_stopped_job', stopped)
  return old
})
function showJob(job) {
  if (job?.running) {
    if (jobToast) toast.update(jobToast, progress(job))
    else jobToast = toast.progress(progress(job), { action: { label: 'Cancel', fn: cancelJob } })
  }
  report(job)
  if (jobToast && !job?.running) endJob() // the panel was restarted and knows nothing of it
}
function endJob() {
  if (jobToast) toast.dismiss(jobToast)
  jobToast = 0
}

let events = null
let running = false
let build = ''
let retry = 0
let offline = 0

export const findVm = (id) => host.vms.find((v) => v.id === id)

function connect() {
  disconnect()
  events = new EventSource('/api/events')
  events.addEventListener('hello', (e) => {
    clearTimeout(offline)
    offline = 0
    host.offline = false
    if (JSON.parse(e.data).build !== build) host.updated = true
  })
  events.addEventListener('state', (e) => {
    const s = JSON.parse(e.data)
    Object.assign(host, { error: s.error, libvirt: s.libvirt, job: s.job, loaded: true })
    showJob(s.job)
    if (!s.error) host.vms = s.vms // while libvirt restarts the last list stays
  })
  events.onerror = () => {
    offline ||= setTimeout(() => { host.offline = true }, 3000)
    if (events.readyState !== EventSource.CLOSED) return // the browser tries again by itself
    clearTimeout(retry)
    retry = setTimeout(async () => {
      // Finds out whether the session has ended: that shows the login page.
      const boot = await apiFetch('/api/bootstrap').catch(() => null)
      if (!running) return
      if (boot && !boot.authenticated) onSignedOut()
      else connect()
    }, 3000)
  }
}

function disconnect() {
  clearTimeout(retry)
  clearTimeout(offline)
  offline = 0
  events?.close()
  events = null
}

let onSignedOut = () => {}
export function start(serverBuild, signedOut) {
  Object.assign(host, { vms: [], error: '', loaded: false, offline: false, updated: false, job: null, busy: {} })
  report = newReporter()
  build = serverBuild
  onSignedOut = signedOut
  running = true
  connect()
}

export function stop() {
  running = false
  disconnect()
  endJob()
}

// A phone in the pocket needs no live data.
watch(onScreen, (on) => {
  if (running) on ? connect() : disconnect()
})

const ACTIONS = {
  start: { doing: 'Starting', done: 'started', failed: 'start', until: (vm) => vm.state === 'running', ignored: 'did not start' },
  'start-iso': { doing: 'Starting', done: 'started from the ISO', failed: 'start', until: (vm) => vm.state === 'running', ignored: 'did not start' },
  resume: { doing: 'Resuming', done: 'resumed', failed: 'resume', until: (vm) => vm.state === 'running', ignored: 'is still paused' },
  shutdown: { doing: 'Shutting down', done: 'is off', failed: 'shut down', until: (vm) => !isOn(vm), force: 'off', ignored: 'is still on', repeat: true },
  restart: { doing: 'Restarting', done: 'restarted', failed: 'restart', until: (vm, before) => vm.boots > before.boots, force: 'reset', ignored: 'did not restart' },
  reset: { doing: 'Restarting', done: 'restarted', failed: 'restart', until: (vm, before) => vm.boots > before.boots, ignored: 'did not restart' },
  off: { doing: 'Turning off', done: 'is off', failed: 'turn off', until: (vm) => !isOn(vm), ignored: 'is still on' },
}
const FORCED = {
  off: { title: 'Force shutdown?', message: (name) => `"${name}" stops at once, like pulling the plug. Unsaved work in it is lost.`, confirmText: 'Force Shutdown' },
  reset: { title: 'Force restart?', message: (name) => `"${name}" restarts at once, like the reset button. Unsaved work in it is lost.`, confirmText: 'Force Restart' },
}
const PATIENCE = 20 * 1000 // for a system to react; it may still do so later
const REPEAT = 5 * 1000 // a system that is still starting ignores the request to shut down

// orGone: a virtual machine that is not in the list counts as well.
function reached(id, until, orGone = true) {
  return new Promise((resolve) => {
    let timer = 0
    const unwatch = watch(() => host.vms, () => {
      const vm = findVm(id)
      if (vm ? !until(vm) : !orGone) return
      clearTimeout(timer)
      queueMicrotask(() => unwatch())
      resolve(true)
    }, { immediate: true })
    timer = setTimeout(() => {
      unwatch()
      resolve(false)
    }, PATIENCE)
  })
}

// Waits until a new virtual machine is in the list.
export const appears = (id) => reached(id, () => true, false)

export async function run(vm, action) {
  const { id, name } = vm
  const a = ACTIONS[action]
  const forced = FORCED[action]
  if (forced && !(await confirmDialog({ ...forced, message: forced.message(name), danger: true }))) return
  // Forcing must work while a shutdown is still waited for.
  if (host.busy[id] && !forced) return
  const before = { boots: findVm(id)?.boots ?? 0 }
  host.busy[id] = action
  const progress = toast.progress(`${a.doing} ${name}…`, { name })
  const mine = () => host.busy[id] === action
  const ask = () => apiFetch(`/api/vms/${id}/${action}`, { method: 'POST' })
  let repeat = 0
  try {
    await ask()
    // Not for a restart: it could restart twice.
    if (a.repeat) repeat = setInterval(() => mine() && ask().catch(() => {}), REPEAT)
    const ok = !a.until || await reached(id, (now) => a.until(now, before))
    if (!mine()) toast.dismiss(progress) // a forced action took over and reports the result
    else if (ok) toast.success(`${name} ${a.done}`, { name, replace: progress })
    else {
      const force = a.force && { label: FORCED[a.force].confirmText, fn: () => run(findVm(id) || vm, a.force) }
      toast.info(`${name} ${a.ignored}`, { name, replace: progress, action: force, duration: 10000 })
    }
  } catch (e) {
    toast.error(`Could not ${a.failed} ${name}: ${e.message}`, { name, replace: progress })
  } finally {
    clearInterval(repeat)
    if (mine()) delete host.busy[id]
  }
}

export const isExported = (vm) => !!host.job?.running && host.job.vm === vm.id

export async function exportVm(vm) {
  try {
    await apiFetch(`/api/vms/${vm.id}/export`, { method: 'POST' })
  } catch (e) {
    toast.error(`Export failed: ${e.message}`, { duration: 10000 })
  }
}

async function cancelJob() {
  try {
    await apiFetch('/api/job/cancel', { method: 'POST', body: JSON.stringify({ id: host.job.id }) })
  } catch (e) {
    toast.error(e.message)
  }
}

// The main button of a virtual machine.
export function mainAction(vm) {
  if (vm.state === 'paused') return { action: 'resume', label: 'Resume', icon: 'play', cls: 'start' }
  if (isOn(vm)) return { action: 'shutdown', label: 'Shut Down', icon: 'power', cls: 'stop' }
  return { action: 'start', label: 'Start', icon: 'play', cls: 'start' }
}

export async function remove(vm) {
  const { id, name } = vm
  if (host.busy[id]) return
  let disks
  try {
    disks = (await apiFetch(`/api/vms/${id}/disks`)).disks
  } catch (e) {
    toast.error(`Could not delete ${name}: ${e.message}`, { name })
    return
  }
  if (!(await confirmDialog({
    title: `Delete ${name}?`,
    message: disks.length ? 'Its disks and snapshots will be deleted.' : 'It has no disk of its own.',
    confirmText: 'Delete',
    danger: true,
  }))) return
  host.busy[id] = 'delete'
  const progress = toast.progress(`Deleting ${name}…`, { name })
  try {
    await apiFetch(`/api/vms/${id}`, { method: 'DELETE', body: JSON.stringify({ disks: disks.map((d) => d.path) }) })
    toast.success(`${name} deleted`, { name, replace: progress })
  } catch (e) {
    toast.error(`Could not delete ${name}: ${e.message}`, { name, replace: progress })
  } finally {
    delete host.busy[id]
  }
}

export function moreActions(vm) {
  return [
    { label: 'Restart', icon: 'restart', disabled: vm.state !== 'running' || !!host.busy[vm.id], action: () => run(vm, 'restart') },
    { sep: true },
    { label: 'Force Restart', icon: 'restart', danger: true, disabled: !isOn(vm), action: () => run(vm, 'reset') },
    { label: 'Force Shutdown', icon: 'power', danger: true, disabled: !isOn(vm), action: () => run(vm, 'off') },
  ]
}
