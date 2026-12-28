import assert from 'node:assert/strict'
import { test } from 'node:test'
import { apiFetch, getCsrfToken, setCsrfToken } from './api.js'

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

test('goes on after signing in again in another tab', async () => {
  let token = 'new'
  const sent = []
  globalThis.fetch = async (path, { headers }) => {
    sent.push(path)
    if (path === '/api/bootstrap') return new Response(JSON.stringify(token ? { authenticated: true, csrfToken: token } : { authenticated: false }))
    return headers['X-CSRF-Token'] === 'new' ? new Response('{"ok":true}') : new Response('{"error":"invalid csrf token"}\n', { status: 403 })
  }
  setCsrfToken('old')
  assert.deepEqual(await apiFetch('/api/a', { method: 'POST', body: '{}' }), { ok: true })
  assert.equal(getCsrfToken(), 'new')
  assert.deepEqual(sent.splice(0), ['/api/a', '/api/bootstrap', '/api/a'])
  token = 'wrong' // asked once more, not forever
  setCsrfToken('old')
  await assert.rejects(apiFetch('/api/a', { method: 'POST' }), (e) => e.status === 403)
  assert.equal(sent.splice(0).length, 3)
  token = ''
  await assert.rejects(apiFetch('/api/a', { method: 'POST' }), (e) => e.status === 403)
  assert.equal(sent.length, 2)
})
