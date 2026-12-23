import { computed, ref, watch } from 'vue'

// Phones get their own layout: a narrow screen, or a phone held sideways. Tablets and
// desktops keep the windows. CSS uses the .phone class, so the rule is only written here.
const query = window.matchMedia('(max-width: 720px), (pointer: coarse) and (max-height: 500px)')
export const isPhone = ref(query.matches)
query.addEventListener('change', (e) => { isPhone.value = e.matches })
const root = document.documentElement
watch(isPhone, (on) => {
  root.classList.toggle('phone', on)
  // The page ends above the keyboard instead of going on behind it. Not on tablets: a page
  // that becomes this low would turn into the phone layout.
  document.querySelector('meta[name=viewport]').content = `width=device-width, initial-scale=1.0${on ? ', interactive-widget=resizes-content' : ''}`
}, { immediate: true })

// .typing on <html> while the keyboard is open: the bottom bar makes room.
const tallest = {} // page height without the keyboard, per width (the phone can be turned)
function checkKeyboard() {
  const { innerWidth: w, innerHeight: h } = window
  tallest[w] = Math.max(tallest[w] || 0, h)
  root.classList.toggle('typing', isPhone.value && h < tallest[w] - 150)
}
window.addEventListener('resize', checkKeyboard)
checkKeyboard()

// A phone freezes pages in the background and drops their connections. Live data pauses
// there and starts fresh on return; desktop tabs simply keep going.
const visible = ref(document.visibilityState === 'visible')
document.addEventListener('visibilitychange', () => { visible.value = document.visibilityState === 'visible' })
export const onScreen = computed(() => visible.value || !isPhone.value)
