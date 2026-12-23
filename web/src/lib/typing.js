// Types text into a virtual machine. Its keyboard only knows keys, so every character is
// turned into the key (and Shift) of a US keyboard.
const PLAIN = {
  ' ': 'Space', '\n': 'Enter', '\t': 'Tab', '`': 'Backquote', '-': 'Minus', '=': 'Equal', '[': 'BracketLeft', ']': 'BracketRight',
  '\\': 'Backslash', ';': 'Semicolon', "'": 'Quote', ',': 'Comma', '.': 'Period', '/': 'Slash',
}
const SHIFTED = {
  '~': 'Backquote', '_': 'Minus', '+': 'Equal', '{': 'BracketLeft', '}': 'BracketRight', '|': 'Backslash', ':': 'Semicolon',
  '"': 'Quote', '<': 'Comma', '>': 'Period', '?': 'Slash',
  '!': 'Digit1', '@': 'Digit2', '#': 'Digit3', $: 'Digit4', '%': 'Digit5', '^': 'Digit6', '&': 'Digit7', '*': 'Digit8', '(': 'Digit9', ')': 'Digit0',
}
const KEYSYMS = { '\n': 0xff0d, '\t': 0xff09 }
export const SHIFT = { keysym: 0xffe1, code: 'ShiftLeft' }
export const MAX_TEXT = 2000

// null: no US keyboard has this character.
export function keyFor(char) {
  const keysym = KEYSYMS[char] ?? char.codePointAt(0)
  if (/^[a-z]$/.test(char)) return { keysym, code: `Key${char.toUpperCase()}`, shift: false }
  if (/^[A-Z]$/.test(char)) return { keysym, code: `Key${char}`, shift: true }
  if (/^[0-9]$/.test(char)) return { keysym, code: `Digit${char}`, shift: false }
  if (Object.hasOwn(PLAIN, char)) return { keysym, code: PLAIN[char], shift: false }
  if (Object.hasOwn(SHIFTED, char)) return { keysym, code: SHIFTED[char], shift: true }
  return null
}

// Keys that may still be held down when a paste shortcut starts the typing.
export const MODIFIERS = [[0xffe3, 'ControlLeft'], [0xffe4, 'ControlRight'], [0xffe1, 'ShiftLeft'], [0xffe2, 'ShiftRight']]

export const normalize = (text) => text.replace(/\r\n?/g, '\n')

// Says what is wrong with the text, or ''.
export function problem(text) {
  if (text.length > MAX_TEXT) return `Too long: ${MAX_TEXT} characters at most`
  const bad = [...new Set([...text].filter((c) => !keyFor(c)))]
  return bad.length ? `Only English letters, digits and symbols can be typed. Remove: ${bad.slice(0, 8).join(' ')}` : ''
}

const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

// send(keysym, code, down). The emulated keyboard holds only a few keys, so it goes slowly.
// Resolves to false when stopped() became true.
export async function typeText(text, send, stopped, delay = 15) {
  for (const char of text) {
    if (stopped()) return false
    const { keysym, code, shift } = keyFor(char)
    if (shift) send(SHIFT.keysym, SHIFT.code, true)
    send(keysym, code, true)
    send(keysym, code, false)
    if (shift) send(SHIFT.keysym, SHIFT.code, false)
    await wait(delay)
  }
  return true
}
