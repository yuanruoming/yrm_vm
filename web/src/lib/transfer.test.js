import assert from 'node:assert/strict'
import { test } from 'node:test'
import { progress, reporter, result } from './transfer.js'

test('progress and result', () => {
  assert.equal(progress({ kind: 'export', name: 'a', done: 1, total: 3 }), 'Exporting a… 33%')
  assert.equal(progress({ kind: 'import', name: 'a', done: 0, total: 0 }), 'Importing a… 0%')
  const job = { kind: 'export', name: 'a', error: '', canceled: false }
  assert.deepEqual(result(job), { kind: 'success', text: 'a exported to data/exports' })
  assert.equal(result({ ...job, error: 'full' }).text, 'Could not export a: full')
  assert.equal(result({ ...job, canceled: true }).kind, 'info')
})

test('each job is reported once', () => {
  const told = []
  const see = reporter((job) => told.push(job.id))
  see({ id: 3, running: false }) // before the page was opened
  see({ id: 4, running: true })
  see({ id: 4, running: false })
  see({ id: 4, running: false })
  see({ id: 5, running: false }) // too quick to be seen running
  see(null) // the panel was restarted
  see({ id: 1, running: false })
  assert.deepEqual(told, [4, 5, 1])
})
