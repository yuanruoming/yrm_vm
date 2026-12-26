import { memory } from './format.js'

export const GB = 2 ** 30
export const inGB = (bytes) => Number((bytes / GB).toFixed(2))
// A rounded number that was not touched must not change the size.
export const toBytes = (value, before) => (before !== undefined && value === inGB(before) ? before : Math.round(value * GB))

const STANDARD = '/var/lib/libvirt/images'
export const folderName = (path) => (path === STANDARD ? 'Default' : path)

let next = 1
// A row of the Storage tab. `old` is the disk as it is on the host.
export const rowOf = (disk) => ({ key: disk.path, old: disk, folder: disk.folder, size: disk.size ? inGB(disk.size) : '' })
export const newRow = (folder, size) => ({ key: next++, old: null, folder, size })

const bytesOf = (row) => (row.old && row.size === '' ? row.old.size : toBytes(row.size, row.old?.size))

// What is wrong with the rows, or ''.
export function problem(rows, folders) {
  const need = {}
  if (rows.some((row) => !row.old && !row.folder)) return 'Choose a folder for the new disk'
  for (const row of rows) {
    if (row.size === '' && row.old && !row.old.size) continue
    if (!(row.size > 0) || (!row.old && row.size < 1)) return 'Disk: 1 GB at least'
    const more = bytesOf(row) - (row.old?.size || 0)
    if (more < 0) return 'A disk can only become larger'
    need[row.folder] = (need[row.folder] || 0) + more
  }
  for (const f of folders) {
    if (need[f.path] > f.free) return `Only ${memory(f.free)} free in ${folderName(f.path)}`
  }
  return ''
}

export const asked = (rows) => rows.map((row) => (row.old ? { path: row.old.path, size: bytesOf(row) } : { folder: row.folder, size: bytesOf(row) }))
export const removed = (disks, rows) => disks.filter((d) => !rows.some((r) => r.old?.path === d.path)).map((d) => d.path)
