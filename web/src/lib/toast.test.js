import assert from 'node:assert/strict'
import { test } from 'node:test'
import { holdToasts, splitName, toast, toastState } from './toast.js'

const shown = () => toastState.items.map((t) => [t.id, t.kind, t.message])

test('a result replaces its progress toast in place', () => {
  const a = toast.progress('Stopping a…', { onClick: () => {} })
  const b = toast.progress('Stopping b…')
  assert.equal(toast.success('a stopped', { replace: a }), a)
  assert.deepEqual(shown(), [[b, 'progress', 'Stopping b…'], [a, 'success', 'a stopped']])
  assert.equal(toastState.items[1].onClick, null)
  toast.dismiss(a)
  const c = toast.error('a failed', { replace: a }) // already gone: a new toast
  assert.notEqual(c, a)
  assert.deepEqual(shown(), [[c, 'error', 'a failed'], [b, 'progress', 'Stopping b…']])
  toast.dismiss(b)
  toast.dismiss(c)
})

test('new toasts wait while the pointer is on one', () => {
  const a = toast.progress('a')
  holdToasts(true)
  const b = toast.progress('b')
  const c = toast.progress('c')
  assert.deepEqual(shown(), [[a, 'progress', 'a']])
  toast.success('b done', { replace: b }) // still waiting, already finished
  toast.dismiss(c)
  holdToasts(false)
  assert.deepEqual(shown(), [[b, 'success', 'b done'], [a, 'progress', 'a']])
  holdToasts(true)
  const d = toast.progress('d')
  toast.dismiss(a)
  toast.dismiss(b)
  assert.deepEqual(shown(), [[d, 'progress', 'd']]) // nothing left under the pointer
  toast.dismiss(d)
})

test('splitName finds the part that may be shortened', () => {
  assert.deepEqual(splitName('Stopping web…', 'web'), ['Stopping ', 'web…', ''])
  assert.deepEqual(splitName('web stopped', 'web'), ['', 'web', ' stopped'])
  assert.deepEqual(splitName('Saved', ''), ['Saved'])
})
