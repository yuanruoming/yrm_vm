import { memory } from './format.js'

export const GB = 2 ** 30
export const inGB = (bytes) => Number((bytes / GB).toFixed(2))
// A rounded number that was not touched must not change the size.
export const toBytes = (value, before) => (before !== undefined && value === inGB(before) ? before : Math.round(value * GB))

let next = 1
// A row of the Storage tab. `old` is the disk as it is on the host.
export const rowOf = (disk) => ({ key: disk.path, old: disk, size: disk.size ? inGB(disk.size) : '' })
export const newRow = (size) => ({ key: next++, old: null, size })

const bytesOf = (row) => (row.old && row.size === '' ? row.old.size : toBytes(row.size, row.old?.size))

// What is wrong with the rows, or ''.
export function problem(rows, free) {
  let need = 0
  for (const row of rows) {
    if (row.size === '' && row.old && !row.old.size) continue
    if (!(row.size > 0) || (!row.old && row.size < 1)) return 'Disk: 1 GB at least'
    const more = bytesOf(row) - (row.old?.size || 0)
    if (more < 0) return 'A disk can only become larger'
    need += more
  }
  return need > free ? `Only ${memory(free)} free` : ''
}

export const asked = (rows) => rows.map((row) => (row.old ? { path: row.old.path, size: bytesOf(row) } : { size: bytesOf(row) }))
export const removed = (disks, rows) => disks.filter((d) => !rows.some((r) => r.old?.path === d.path)).map((d) => d.path)
