import assert from 'node:assert/strict'
import test from 'node:test'
import { dateTime, memory, rate, stateText, usage } from './format.js'

test('sizes and rates', () => {
  const GB = 2 ** 30
  assert.equal(usage(1.7 * GB, 2 * GB), '1.7 / 2 GB')
  assert.equal(usage(0, 40 * GB), '0 / 40 GB')
  assert.equal(usage(100 * 2 ** 20, GB / 2), '100 / 512 MB')
  assert.equal(memory(GB / 4), '256 MB')
  assert.deepEqual([0, 999, 1000, 1024 * 500, 2 ** 21].map(rate), ['0 B/s', '999 B/s', '1.0 KB/s', '500 KB/s', '2.0 MB/s'])
  assert.equal(dateTime(new Date(2026, 0, 5, 8, 3)), '2026-01-05 08:03')
})

test('says why it is paused', () => {
  assert.equal(stateText({ state: 'paused' }), 'Paused')
  assert.equal(stateText({ state: 'paused', diskFull: true }), 'Server disk full')
  assert.equal(stateText({ state: 'running', diskFull: false }), 'Running')
})
