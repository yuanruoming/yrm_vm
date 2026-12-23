import assert from 'node:assert/strict'
import test from 'node:test'
import { keyFor, normalize, problem, typeText } from './typing.js'

test('every printable ASCII character has a key', () => {
  for (let c = 32; c < 127; c++) assert.ok(keyFor(String.fromCharCode(c)), String.fromCharCode(c))
  assert.deepEqual(keyFor('O'), { keysym: 79, code: 'KeyO', shift: true })
  assert.deepEqual(keyFor('0'), { keysym: 48, code: 'Digit0', shift: false })
  assert.equal(keyFor('中'), null)
})

test('problem names what cannot be typed', () => {
  assert.equal(problem('wget -O - http://1.2.3.4:80/\n'), '')
  assert.match(problem('ab中文中'), /Remove: 中 文$/)
  assert.match(problem('a'.repeat(2001)), /Too long/)
  assert.equal(normalize('a\r\nb\rc'), 'a\nb\nc')
})

test('typing holds Shift and can be stopped', async () => {
  const sent = []
  const send = (keysym, code, down) => sent.push((down ? '+' : '-') + code)
  assert.equal(await typeText('a:', send, () => false, 0), true)
  assert.deepEqual(sent, ['+KeyA', '-KeyA', '+ShiftLeft', '+Semicolon', '-Semicolon', '-ShiftLeft'])
  assert.equal(await typeText('abc', send, () => sent.length > 6, 0), false)
})
