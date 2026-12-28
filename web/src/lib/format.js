export function memory(bytes) {
  const mb = bytes / 2 ** 20
  return mb < 1024 ? `${Math.round(mb)} MB` : `${Number((mb / 1024).toFixed(1))} GB`
}

// "1.7 / 2 GB": both in the unit of the total.
export function usage(used, total) {
  const [unit, name] = total < 2 ** 30 ? [2 ** 20, 'MB'] : [2 ** 30, 'GB']
  const n = (v) => Number((v / unit).toFixed(name === 'MB' ? 0 : 1))
  return `${n(used)} / ${n(total)} ${name}`
}

export function rate(bytes) {
  if (bytes < 1000) return `${bytes} B/s`
  const kb = bytes / 1024
  if (kb < 1000) return `${kb.toFixed(kb < 10 ? 1 : 0)} KB/s`
  return `${(kb / 1024).toFixed(1)} MB/s`
}

// "2026-12-25 08:30", in the time of this computer.
export function dateTime(date) {
  const two = (n) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())} ${two(date.getHours())}:${two(date.getMinutes())}`
}

const STATES = { running: 'Running', paused: 'Paused', stopping: 'Shutting down', off: 'Off', crashed: 'Crashed' }
export const stateText = (vm) => (vm.diskFull ? 'Server disk full' : STATES[vm.state])

export const isOn = (vm) => ['running', 'paused', 'stopping'].includes(vm?.state)
