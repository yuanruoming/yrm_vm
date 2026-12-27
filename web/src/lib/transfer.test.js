import assert from 'node:assert/strict'
import { test } from 'node:test'
import { progress, reporter, result } from './transfer.js'

test('progress and result', () => {
  assert.equal(progress({ kind: 'export', name: 'a', done: 1, total: 3 }), 'Exporting… 33%')
  assert.equal(progress({ kind: 'import', name: 'a', done: 0, total: 0 }), 'Importing… 0%')
  const job = { kind: 'export', name: 'a', error: '', canceled: false }
  assert.deepEqual(result(job), { kind: 'success', text: 'Exported' })
  assert.equal(result({ ...job, error: 'full' }).text, 'Export failed: full')
  assert.equal(result({ ...job, canceled: true }).text, 'Export canceled')
})

test('each job is reported once', () => {
  const told = []
  const see = reporter((job) => told.push(job.id), () => assert.fail())
  see({ id: 3, running: false }) // before the page was opened
  see({ id: 4, running: true })
  see({ id: 4, running: false })
  see({ id: 4, running: false })
  see({ id: 5, running: false }) // too quick to be seen running
  see(null) // the panel was restarted
  see({ id: 1, running: false })
  assert.deepEqual(told, [4, 5, 1])
})

test('a job that was cut off is reported once, also to a page that is opened later', () => {
  const told = []
  let last = 0
  const open = () => reporter((job) => told.push(job.id), (stopped) => stopped === last || !(last = stopped))
  const cut = { id: 4, running: false, stopped: 99 }
  const see = open()
  see({ id: 4, running: true, stopped: 0 })
  see(cut) // the panel is back
  see(cut)
  assert.deepEqual(told, [4])
  open()(cut)
  assert.deepEqual(told, [4])
  open()({ ...cut, id: 1, stopped: 100 })
  assert.deepEqual(told, [4, 1])
})
