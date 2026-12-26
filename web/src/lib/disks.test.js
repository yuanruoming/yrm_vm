import assert from 'node:assert/strict'
import test from 'node:test'
import { asked, GB, newRow, problem, removed, rowOf } from './disks.js'

const free = 10 * GB
const old = { path: '/a/x.qcow2', size: 20 * GB + 12345 }

test('an untouched size stays exactly the same', () => {
  const row = rowOf(old)
  assert.equal(problem([row], free), '')
  assert.deepEqual(asked([row]), [{ path: old.path, size: old.size }])
})

test('sizes and free space', () => {
  const row = (size) => ({ ...rowOf(old), size })
  assert.equal(problem([row(19)], free), 'A disk can only become larger')
  assert.equal(problem([row('')], free), 'Disk: 1 GB at least')
  assert.equal(problem([row(25), newRow(5)], free), '')
  assert.equal(problem([row(25), newRow(6)], free), 'Only 10 GB free')
  assert.equal(problem([newRow(0.5)], free), 'Disk: 1 GB at least')
})

test('a disk whose file is missing has no size and keeps it', () => {
  const row = rowOf({ path: '/b/x', size: 0, missing: true })
  assert.equal(problem([row], free), '')
  assert.deepEqual(asked([row]), [{ path: '/b/x', size: 0 }])
})

test('deleted and new disks', () => {
  const second = { path: '/a/x-2.qcow2', size: GB }
  const rows = [rowOf(old), newRow(1)]
  assert.deepEqual(removed([old, second], rows), [second.path])
  assert.deepEqual(asked(rows)[1], { size: GB })
})
