export function memory(bytes) {
  const mb = bytes / 2 ** 20
  return mb < 1024 ? `${Math.round(mb)} MB` : `${Number((mb / 1024).toFixed(1))} GB`
}

export const STATES = { running: 'Running', paused: 'Paused', stopping: 'Shutting down', off: 'Off', crashed: 'Crashed' }

export const isOn = (vm) => ['running', 'paused', 'stopping'].includes(vm?.state)
