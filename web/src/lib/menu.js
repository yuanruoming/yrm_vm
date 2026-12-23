import { reactive } from 'vue'

// One shared popup menu (right-click menus and ••• buttons), rendered by <MenuHost /> in App.vue.
// item: { label, icon?, danger?, disabled?, dot?, action: () => void }
//       or { sep: true } or { heading: 'Group title' }
// Long lists (pickers) may also use: status ('running' | 'stopped' | 'problem': a state dot),
//   meta (dim text on the right), keywords (extra search text), always (kept while searching).
// opts.search: show a search box on top (the menu's size and side are then locked while typing).
export const menuState = reactive({
  open: false,
  x: 0,
  y: 0,
  // When anchored to a button, the menu aligns to its bottom-right edge.
  anchor: null,
  items: [],
  search: false,
  placeholder: '',
  empty: '',
})

function clean(items) {
  // Drop leading/trailing/double separators produced by conditional items.
  const out = []
  for (const it of items.filter(Boolean)) {
    if (it.sep && out.length && out[out.length - 1].heading) out.pop() // empty group
    if (it.sep && (!out.length || out[out.length - 1].sep)) continue
    if (it.heading && out.length && out[out.length - 1].heading) out.pop() // empty group
    out.push(it)
  }
  while (out.length && (out[out.length - 1].sep || out[out.length - 1].heading)) out.pop()
  return out
}

function options(opts = {}) {
  return {
    search: !!opts.search,
    placeholder: opts.placeholder || 'Search…',
    empty: opts.empty || 'No matches',
  }
}

export function openMenuAt(x, y, items, opts) {
  Object.assign(menuState, { open: true, x, y, anchor: null, items: clean(items), ...options(opts) })
}

export function openMenuForAnchor(el, items, opts) {
  Object.assign(menuState, { open: true, x: 0, y: 0, anchor: el, items: clean(items), ...options(opts) })
}

// Use as a contextmenu handler: openContextMenu(event, items).
export function openContextMenu(ev, items) {
  ev.preventDefault()
  ev.stopPropagation()
  openMenuAt(ev.clientX, ev.clientY, items)
}

export function closeMenu() {
  menuState.open = false
  menuState.anchor = null
}
