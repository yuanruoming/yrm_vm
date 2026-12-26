import assert from 'node:assert/strict'
import { test } from 'node:test'
import { above, nameOf, progress, reporter, result } from './transfer.js'

test('paths', () => {
  assert.equal(nameOf('/data/a b/x.tar'), 'x.tar')
  assert.equal(above('/data/a b'), '/data')
  assert.equal(above('/data'), '')
})

test('progress and result', () => {
  assert.equal(progress({ done: 512 * 2 ** 20, total: 2 ** 30 }), '50% (512 MB of 1 GB)')
  assert.equal(progress({ done: 0, total: 0 }), '0% (0 MB of 0 MB)')
  const job = { kind: 'export', name: 'a', file: '/data/a.tar', error: '', canceled: false }
  assert.deepEqual(result(job), { kind: 'success', text: 'a exported' })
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
