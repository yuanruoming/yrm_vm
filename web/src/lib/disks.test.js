import assert from 'node:assert/strict'
import test from 'node:test'
import { asked, folderName, GB, newRow, problem, removed, rowOf } from './disks.js'

const folders = [{ path: '/a', free: 10 * GB, available: true }]
const old = { path: '/a/x.qcow2', folder: '/a', size: 20 * GB + 12345 }

test('an untouched size stays exactly the same', () => {
  const row = rowOf(old)
  assert.equal(problem([row], folders), '')
  assert.deepEqual(asked([row]), [{ path: old.path, size: old.size }])
})

test('sizes and free space', () => {
  const row = (size) => ({ ...rowOf(old), size })
  assert.equal(problem([row(19)], folders), 'A disk can only become larger')
  assert.equal(problem([row('')], folders), 'Disk: 1 GB at least')
  assert.equal(problem([row(25), newRow('/a', 5)], folders), '')
  assert.equal(problem([row(25), newRow('/a', 6)], folders), 'Only 10 GB free in /a')
  assert.equal(problem([newRow('/a', 0.5)], folders), 'Disk: 1 GB at least')
})

test('a folder has to be chosen', () => {
  assert.equal(problem([newRow('', 5)], folders), 'Choose a folder for the new disk')
  assert.deepEqual(['/var/lib/libvirt/images', '/data/vm'].map(folderName), ['Default', '/data/vm'])
})

test('a disk whose file is missing has no size and keeps it', () => {
  const row = rowOf({ path: '/b/x', folder: '/b', size: 0, missing: true })
  assert.equal(problem([row], folders), '')
  assert.deepEqual(asked([row]), [{ path: '/b/x', size: 0 }])
})

test('deleted and new disks', () => {
  const second = { path: '/a/x-2.qcow2', folder: '/a', size: GB }
  const rows = [rowOf(old), newRow('/a', 1)]
  assert.deepEqual(removed([old, second], rows), [second.path])
  assert.deepEqual(asked(rows)[1], { folder: '/a', size: GB })
})
