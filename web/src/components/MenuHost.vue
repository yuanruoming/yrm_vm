<script setup>
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { closeMenu, menuState } from '../lib/menu'
import { isPhone } from '../lib/phone'
import Icon from './Icon.vue'

const menuRef = ref(null)
const listRef = ref(null)
const inputRef = ref(null)
const pos = ref({ top: 0, left: 0 })
const query = ref('')
const active = ref(-1) // keyboard / hover highlight, index into `visible`
const lockedHeight = ref(0) // searchable menus keep their opening size while filtering
const scrolls = ref(false) // list taller than the menu: reserve room for the scrollbar

function place() {
  const el = menuRef.value
  const w = el?.offsetWidth || 190
  const h = el?.offsetHeight || 200
  const vw = window.innerWidth
  const vh = window.innerHeight
  let top
  let left
  if (menuState.anchor) {
    const r = menuState.anchor.getBoundingClientRect()
    top = r.bottom + 6
    if (top + h > vh - 8) top = r.top - h - 6
    left = r.right - w
  } else {
    top = menuState.y
    left = menuState.x
    if (top + h > vh - 8) top = menuState.y - h
    if (left + w > vw - 8) left = menuState.x - w
  }
  pos.value = { top: Math.max(8, top), left: Math.max(8, Math.min(left, vw - w - 8)) }
}

const isItem = (it) => it && !it.sep && !it.heading
const canRun = (it) => isItem(it) && !it.disabled

// Filtered list: a group heading stays only while one of its items matches; `always` items stay.
const visible = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!menuState.search || !q) return menuState.items
  const out = []
  let heading = null
  let sepPending = false
  for (const it of menuState.items) {
    if (it.sep) { heading = null; sepPending = true; continue }
    if (it.heading) { heading = it; continue }
    const hay = `${it.label} ${it.meta || ''} ${it.keywords || ''}`.toLowerCase()
    if (!it.always && !hay.includes(q)) continue
    if (sepPending && out.length) out.push({ sep: true })
    sepPending = false
    if (heading) { out.push(heading); heading = null }
    out.push(it)
  }
  return out
})
const noMatch = computed(() => !!query.value.trim() && !visible.value.some((it) => isItem(it) && !it.always))

watch(query, () => {
  active.value = noMatch.value ? -1 : visible.value.findIndex((it) => canRun(it) && !it.always)
  if (listRef.value) listRef.value.scrollTop = 0
})

function move(step) {
  const list = visible.value
  if (!list.some(canRun)) return
  let i = active.value
  for (let n = 0; n < list.length; n++) {
    i = (i + step + list.length) % list.length
    if (canRun(list[i])) break
  }
  active.value = i
  nextTick(() => listRef.value?.querySelector('.mh-item.active')?.scrollIntoView({ block: 'nearest' }))
}

function onOutside(e) {
  if (isPhone.value) return // the sheet's backdrop takes the tap, so nothing below it gets a click
  if (menuRef.value?.contains(e.target)) return
  if (menuState.anchor?.contains(e.target)) return // the ••• button toggles itself
  closeMenu()
}
function onKey(e) {
  if (e.key === 'Escape') {
    e.preventDefault() // or Chrome also runs the Back action (lib/back.js)
    e.stopPropagation()
    closeMenu()
  } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    e.stopPropagation()
    move(e.key === 'ArrowDown' ? 1 : -1)
  } else if (e.key === 'Enter') {
    const it = visible.value[active.value]
    if (!menuState.search && !canRun(it)) return
    e.preventDefault()
    e.stopPropagation()
    if (canRun(it)) run(it)
  }
}
// The keyboard of a phone changes the size of the page: that must not close the menu it is for.
const onResize = () => { if (!isPhone.value) closeMenu() }
// Scrolling the page closes the menu; scrolling the menu's own list does not.
function onScroll(e) {
  if (menuRef.value?.contains(e.target)) return
  closeMenu()
}

function listen(on) {
  const fn = on ? 'addEventListener' : 'removeEventListener'
  document[fn]('pointerdown', onOutside, true)
  document[fn]('keydown', onKey, true)
  document[fn]('scroll', onScroll, true)
  window[fn]('resize', onResize)
  window[fn]('blur', closeMenu)
}

watch(() => [menuState.open, menuState.x, menuState.y, menuState.anchor, menuState.items], async () => {
  listen(false)
  query.value = ''
  active.value = -1
  lockedHeight.value = 0
  scrolls.value = false
  if (!menuState.open) return
  place()
  await nextTick()
  const list = listRef.value
  scrolls.value = !!list && list.scrollHeight > list.clientHeight + 1
  await nextTick()
  place()
  // Size and side are decided once, here; typing in the search box never moves the menu.
  if (menuState.search && menuRef.value) {
    lockedHeight.value = menuRef.value.offsetHeight
    inputRef.value?.focus()
    active.value = menuState.items.findIndex((it) => canRun(it) && !it.always)
  }
  listen(true)
})

function run(item) {
  if (item.disabled) return
  closeMenu()
  item.action?.()
}

onUnmounted(() => listen(false))
</script>

<template>
  <div v-if="menuState.open && isPhone" class="mh-backdrop" @click="closeMenu" @contextmenu.prevent></div>
  <div
    v-if="menuState.open"
    ref="menuRef"
    class="mh-menu"
    :class="{ searchable: menuState.search, sheet: isPhone }"
    :style="{ top: pos.top + 'px', left: pos.left + 'px', height: lockedHeight ? lockedHeight + 'px' : null }"
    role="menu"
    @contextmenu.prevent
  >
    <label v-if="menuState.search" class="mh-search">
      <Icon name="search" :size="13" />
      <input ref="inputRef" v-model="query" type="text" :placeholder="menuState.placeholder" spellcheck="false" autocomplete="off" />
    </label>
    <div ref="listRef" class="mh-list" :class="{ scrolls }">
      <div v-if="noMatch" class="mh-empty">{{ menuState.empty }}</div>
      <template v-for="(item, i) in visible" :key="i">
        <div v-if="item.sep" class="mh-sep"></div>
        <div v-else-if="item.heading" class="mh-head">{{ item.heading }}</div>
        <button
          v-else
          type="button"
          role="menuitem"
          class="mh-item"
          :class="{ danger: item.danger, disabled: item.disabled, active: i === active }"
          :aria-disabled="item.disabled ? 'true' : 'false'"
          @mouseenter="active = canRun(item) ? i : -1"
          @click="run(item)"
        >
          <Icon v-if="item.icon" :name="item.icon" :size="14" />
          <span v-else class="mh-noic"></span>
          <i v-if="item.status" class="mh-state" :class="item.status"></i>
          <span class="mh-label">{{ item.label }}</span>
          <span v-if="item.meta" class="mh-meta">{{ item.meta }}</span>
          <i v-if="item.dot" class="mh-dot"></i>
          <Icon v-if="item.checked" name="check" :size="16" class="mh-check" />
        </button>
      </template>
    </div>
  </div>
</template>

<style scoped>
.mh-menu {
  position: fixed;
  z-index: 105;
  min-width: 190px;
  max-height: min(420px, 70vh);
  padding: 5px;
  border-radius: 12px;
  background: rgba(22, 28, 42, 0.98);
  border: 1px solid rgba(255, 255, 255, 0.16);
  box-shadow: 0 14px 40px rgba(0, 0, 0, 0.45);
  backdrop-filter: blur(16px);
  display: flex;
  flex-direction: column;
  color: #f3f6fc;
}
.mh-menu.searchable { width: 290px; }
.mh-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  scrollbar-width: thin;
  scrollbar-color: rgba(255, 255, 255, 0.22) transparent;
}
/* A long list gets its own scrollbar lane instead of the bar covering the right-side text. */
.mh-list.scrolls {
  scrollbar-gutter: stable;
  padding-right: 3px;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.mh-search {
  flex: none;
  display: flex;
  align-items: center;
  gap: 7px;
  margin: 1px 1px 5px;
  padding: 0 9px;
  height: 30px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.07);
  border: 1px solid rgba(255, 255, 255, 0.12);
  color: rgba(255, 255, 255, 0.5);
}
.mh-search:focus-within { border-color: rgba(96, 165, 250, 0.6); }
.mh-search input {
  flex: 1;
  min-width: 0;
  background: none;
  border: none;
  outline: none;
  color: #f3f6fc;
  font-size: 12.5px;
}
.mh-head {
  flex: none;
  padding: 7px 10px 3px;
  font-size: 10.5px;
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  color: rgba(255, 255, 255, 0.4);
}
.mh-empty { padding: 9px 10px; font-size: 12.5px; color: rgba(255, 255, 255, 0.4); }
.mh-sep { flex: none; height: 1px; margin: 4px 6px; background: rgba(255, 255, 255, 0.1); }
.mh-item {
  flex: none;
  display: flex;
  align-items: center;
  gap: 9px;
  width: 100%;
  padding: 7px 10px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: rgba(255, 255, 255, 0.88);
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
  white-space: nowrap;
}
.mh-noic { width: 14px; flex: none; }
.mh-label { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.mh-meta { margin-left: auto; padding-left: 10px; font-size: 11.5px; color: rgba(255, 255, 255, 0.42); font-variant-numeric: tabular-nums; }
.mh-state { width: 7px; height: 7px; border-radius: 50%; flex: none; margin-right: -2px; }
.mh-state.running { background: var(--c-ok, #22c55e); }
.mh-state.problem { background: var(--c-warn, #f59e0b); }
.mh-state.stopped { background: transparent; border: 1.5px solid rgba(255, 255, 255, 0.35); }
.mh-dot { width: 7px; height: 7px; margin-left: auto; border-radius: 50%; background: var(--c-warn, #f59e0b); flex: none; }
.mh-meta + .mh-dot { margin-left: 8px; }
.mh-check { margin-left: auto; color: var(--c-accent-text); }
.mh-meta + .mh-check { margin-left: 4px; }
.mh-item.active { background: rgba(255, 255, 255, 0.1); }
.mh-item.danger { color: #fca5a5; }
.mh-item.danger.active { background: rgba(239, 68, 68, 0.18); }
.mh-item.disabled { opacity: 0.38; cursor: not-allowed; }

/* Phone: a sheet from the bottom edge. With a search box it sits at the top, clear of the keyboard. */
.mh-backdrop { position: fixed; inset: 0; z-index: 104; background: rgba(0, 0, 0, 0.5); animation: mh-fade 0.15s ease; }
.mh-menu.sheet { top: auto !important; left: 0 !important; right: 0; bottom: 0; width: auto; padding: 10px 8px 14px; border-width: 1px 0 0; border-radius: 20px 20px 0 0; animation: mh-up 0.18s ease; }
.mh-menu.sheet.searchable { top: 0 !important; bottom: auto; height: auto !important; border-width: 0 0 1px; border-radius: 0 0 20px 20px; animation: mh-fade 0.15s ease; }
.sheet .mh-item { min-height: 48px; padding: 0 14px; gap: 14px; font-size: 15px; }
.sheet .mh-search { height: 42px; }
.sheet .mh-search input { font-size: 15px; }
@keyframes mh-up { from { transform: translateY(100%); } }
@keyframes mh-fade { from { opacity: 0; } }
</style>
