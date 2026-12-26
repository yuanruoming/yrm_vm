export function progress(job) {
  const percent = job.total ? Math.floor((job.done / job.total) * 100) : 0
  return `${job.kind === 'export' ? 'Exporting' : 'Importing'} ${job.name}… ${percent}%`
}

export function result(job) {
  if (job.canceled) return { kind: 'info', text: `${job.kind === 'export' ? 'Export' : 'Import'} of ${job.name} canceled` }
  if (job.error) return { kind: 'error', text: `Could not ${job.kind} ${job.name}: ${job.error}` }
  return { kind: 'success', text: job.kind === 'export' ? `${job.name} exported to data/exports` : `${job.name} imported` }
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
