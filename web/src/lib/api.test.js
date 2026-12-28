import assert from 'node:assert/strict'
import { test } from 'node:test'
import { apiFetch } from './api.js'

const answer = (body, init) => { globalThis.fetch = async () => new Response(body, init) }

test('an answer that is not from the server is not a success', async () => {
  const notOurs = (e) => e.status === undefined && e.message === 'No valid answer from the server'
  answer('<h1>Welcome</h1>', { status: 200, headers: { 'Content-Type': 'text/html' } })
  await assert.rejects(apiFetch('/api/a', { method: 'DELETE' }), notOurs)
  answer('{"items": [{"na') // cut off
  await assert.rejects(apiFetch('/api/a'), notOurs)
  answer('')
  await assert.rejects(apiFetch('/api/a'), notOurs)
})

test('errors keep their message, status and data', async () => {
  answer('{"error":"already exists","exists":true}', { status: 409 })
  await assert.rejects(apiFetch('/api/a'), (e) => e.status === 409 && e.message === 'Already exists' && e.data.exists)
  answer('<h1>Bad Gateway</h1>', { status: 502 })
  await assert.rejects(apiFetch('/api/a'), (e) => e.status === 502 && e.message === 'Request failed (502)' && !e.data.exists)
  answer('{"id":1}')
  assert.deepEqual(await apiFetch('/api/a'), { id: 1 })
})
