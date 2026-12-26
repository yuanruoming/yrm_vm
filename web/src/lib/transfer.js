// Only one runs at a time, so its name is not needed.
const noun = (job) => (job.kind === 'export' ? 'Export' : 'Import')

export function progress(job) {
  const percent = job.total ? Math.floor((job.done / job.total) * 100) : 0
  return `${noun(job)}ing… ${percent}%`
}

export function result(job) {
  if (job.canceled) return { kind: 'info', text: `${noun(job)} canceled` }
  if (job.error) return { kind: 'error', text: `${noun(job)} failed: ${job.error}` }
  return { kind: 'success', text: `${noun(job)}ed` }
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
