import assert from 'node:assert/strict'
import test from 'node:test'
import { roomForBars } from './bars.js'

test('room for scrollbars only where they show up', () => {
  const room = (w, h) => Object.values(roomForBars({ width: 1280, height: 800 }, { width: w, height: h }))
  assert.deepEqual(room(1280, 800), [0, 0])
  assert.deepEqual(room(1100, 900), [16, 0])
  assert.deepEqual(room(1400, 575), [0, 16])
  assert.deepEqual(room(1100, 575), [16, 16])
  // The bar of one side makes the other side too small as well.
  assert.deepEqual(room(1100, 810), [16, 16])
  assert.deepEqual(room(1290, 575), [16, 16])
})
