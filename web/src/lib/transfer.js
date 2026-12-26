import { memory } from './format.js'

export const nameOf = (path) => path.slice(path.lastIndexOf('/') + 1)
export const above = (path) => path.slice(0, path.lastIndexOf('/'))

// The part of the job line that changes: "45% (2.1 GB of 4.6 GB)".
export function progress(job) {
  const percent = job.total ? Math.floor((job.done / job.total) * 100) : 0
  return `${percent}% (${memory(job.done)} of ${memory(job.total)})`
}

export function result(job) {
  if (job.canceled) return { kind: 'info', text: `${job.kind === 'export' ? 'Export' : 'Import'} of ${job.name} canceled` }
  if (job.error) return { kind: 'error', text: `Could not ${job.kind} ${job.name}: ${job.error}` }
  return { kind: 'success', text: `${job.name} ${job.kind}ed` }
}

// Tells once about each job that ends. The one that had ended before the page was opened is
// old news.
export function reporter(tell) {
  let told = null
  return (job) => {
    if (!job) told = 0
    else if (job.running) told = job.id - 1
    else if (told === null) told = job.id
    else if (job.id !== told) {
      told = job.id
      tell(job)
    }
  }
}
