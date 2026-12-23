<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { apiFetch } from '../lib/api'

// Full-screen sign-in (or first-run setup) shown before the home page.
const props = defineProps({
  setupRequired: Boolean,
  title: { type: String, default: 'YRM VM' },
})
const emit = defineEmits(['authenticated'])

const mode = ref(props.setupRequired ? 'setup' : 'login')
watch(() => props.setupRequired, (v) => { mode.value = v ? 'setup' : 'login' })

const form = ref({ username: '', password: '', confirm: '', remember: true })
const error = ref('')
const busy = ref(false)
const userRef = ref(null)

// Clock, like a NAS / desktop lock screen.
const now = ref(new Date())
let clock = null
const timeText = computed(() => now.value.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }))
const dateText = computed(() => now.value.toLocaleDateString([], { weekday: 'long', day: 'numeric', month: 'long' }))

onMounted(async () => {
  clock = setInterval(() => { now.value = new Date() }, 10000)
  await nextTick()
  userRef.value?.focus()
})
onUnmounted(() => clearInterval(clock))

async function login() {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    await apiFetch('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username: form.value.username.trim(), password: form.value.password, remember: form.value.remember }),
    })
    form.value.password = ''
    emit('authenticated')
  } catch (e) {
    if (e.status === 409) {
      mode.value = 'setup'
      return
    }
    error.value = e.message || 'Sign in failed'
    form.value.password = ''
  } finally {
    busy.value = false
  }
}

async function setup() {
  if (busy.value) return
  error.value = ''
  const f = form.value
  const name = f.username.trim()
  if (!name) return (error.value = 'Username is required')
  if (/\s/.test(name)) return (error.value = 'Username cannot contain spaces')
  if (f.password.length < 8) return (error.value = 'Password must be at least 8 characters')
  if (f.password !== f.confirm) return (error.value = 'Passwords do not match')
  busy.value = true
  try {
    await apiFetch('/api/auth/setup', {
      method: 'POST',
      body: JSON.stringify({ username: name, password: f.password }),
    })
    emit('authenticated')
  } catch (e) {
    if (e.status === 403) {
      mode.value = 'login'
      error.value = 'Setup was already completed. Please sign in.'
      return
    }
    error.value = e.message || 'Setup failed'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="ls">
    <div class="ls-clock">
      <div class="ls-time">{{ timeText }}</div>
      <div class="ls-date">{{ dateText }}</div>
    </div>

    <form v-if="mode === 'login'" class="ls-card" @submit.prevent="login">
      <img class="ls-logo" src="/favicon.svg" alt="" />
      <h1 class="ls-title">{{ title }}</h1>
      <p class="ls-sub">Sign in to continue</p>
      <input ref="userRef" v-model="form.username" class="text-in ls-in" type="text" placeholder="Username" autocomplete="username" autocapitalize="off" spellcheck="false" required />
      <input v-model="form.password" class="text-in ls-in" type="password" placeholder="Password" autocomplete="current-password" required />
      <label class="check ls-remember">
        <input v-model="form.remember" type="checkbox" />
        <span>Remember me</span>
      </label>
      <p v-if="error" class="ls-err">{{ error }}</p>
      <button type="submit" class="btn primary ls-btn" :class="{ busy }" :disabled="busy">Sign In</button>
    </form>

    <form v-else class="ls-card" @submit.prevent="setup">
      <img class="ls-logo" src="/favicon.svg" alt="" />
      <h1 class="ls-title">Welcome</h1>
      <p class="ls-sub">Create the admin account for {{ title }}</p>
      <input ref="userRef" v-model="form.username" class="text-in ls-in" type="text" placeholder="Username" autocomplete="username" autocapitalize="off" spellcheck="false" required />
      <input v-model="form.password" class="text-in ls-in" type="password" placeholder="Password (min 8 characters)" autocomplete="new-password" required />
      <input v-model="form.confirm" class="text-in ls-in" type="password" placeholder="Confirm password" autocomplete="new-password" required />
      <p v-if="error" class="ls-err">{{ error }}</p>
      <button type="submit" class="btn primary ls-btn" :class="{ busy }" :disabled="busy">Create Account</button>
    </form>
  </div>
</template>

<style scoped>
.ls-logo { width: 52px; height: 52px; align-self: center; margin-bottom: 4px; filter: drop-shadow(0 6px 16px rgba(0, 0, 0, 0.35)); }
.ls {
  position: fixed;
  inset: 0;
  z-index: 50;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 40px;
  padding: 24px;
  background: rgba(5, 8, 16, 0.45);
  color: #f3f6fc;
}
.ls-clock { text-align: center; text-shadow: 0 2px 18px rgba(0, 0, 0, 0.35); }
.ls-time { font-size: 72px; font-weight: 300; letter-spacing: -1px; line-height: 1; }
.ls-date { font-size: 16px; margin-top: 10px; color: rgba(255, 255, 255, 0.8); }
.ls-card {
  width: min(340px, 92vw);
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 26px 24px 22px;
  border-radius: 22px;
  background: rgba(20, 25, 38, 0.72);
  border: 1px solid var(--c-border-strong);
  box-shadow: var(--shadow-dialog);
}
.ls-title { font-size: 20px; font-weight: 600; text-align: center; }
.ls-sub { font-size: var(--fs-sm); color: var(--c-text-3); text-align: center; margin: -6px 0 6px; }
.ls-in { padding: 11px 13px; font-size: 14px; border-radius: 11px; }
.ls-remember { align-self: flex-start; font-size: 13px; }
.ls-err { color: var(--c-danger-text); font-size: var(--fs-sm); }
.ls-btn { margin-top: 4px; padding: 11px; border-radius: 11px; font-size: 14px; font-weight: 500; }
.phone .ls { background: var(--ph-bg); backdrop-filter: none; }
.phone .ls-card { background: var(--ph-card); border: none; }
.phone .ls-in { font-size: 16px; }
@media (max-height: 560px) {
  .ls-clock { display: none; }
}
</style>
