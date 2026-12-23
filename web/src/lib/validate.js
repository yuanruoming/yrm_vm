// The browser's validation bubbles and tooltips ("Please fill out this field") never show.
// Constraint validation still blocks the submit; the first empty / malformed field
// just gets the cursor. The field itself is the hint: no popup, no red frame.
let focused = false

export function installFormValidation() {
  // Chrome / Edge also show the validation message as a hover tooltip on an empty
  // required field; an empty title replaces it.
  document.addEventListener('mouseover', (e) => {
    const t = e.target
    if (t instanceof HTMLElement && t.matches('input[required], textarea[required], select[required]') && !t.hasAttribute('title')) {
      t.setAttribute('title', '')
    }
  }, true)
  document.addEventListener('invalid', (e) => {
    e.preventDefault()
    if (focused) return
    focused = true
    e.target.focus()
    setTimeout(() => { focused = false })
  }, true)
}
