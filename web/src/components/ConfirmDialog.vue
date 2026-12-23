<script setup>
import { nextTick, onUnmounted, ref, watch } from 'vue'
import { confirmState, resolveConfirm } from '../lib/confirm'

const okRef = ref(null)

function onKey(e) {
  if (!confirmState.open) return
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    resolveConfirm(false)
  } else if (e.key === 'Enter' && !(document.activeElement !== okRef.value && document.activeElement?.closest('.cf-actions'))) {
    e.preventDefault()
    e.stopPropagation()
    resolveConfirm(true)
  }
}

watch(() => confirmState.open, async (open) => {
  if (open) {
    // Capture phase so Esc/Enter don't also reach modals underneath.
    window.addEventListener('keydown', onKey, true)
    await nextTick()
    okRef.value?.focus()
  } else {
    window.removeEventListener('keydown', onKey, true)
  }
})

onUnmounted(() => window.removeEventListener('keydown', onKey, true))
</script>

<template>
  <Transition name="cf">
    <div v-if="confirmState.open" class="cf-backdrop">
      <div class="cf-card" role="alertdialog" aria-modal="true" :aria-label="confirmState.title">
        <div class="cf-icon" :class="{ danger: confirmState.danger }">
          <svg v-if="confirmState.danger" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z"/><path d="M12 9v4"/><path d="M12 17h.01"/></svg>
          <svg v-else viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/></svg>
        </div>
        <h3 class="cf-title">{{ confirmState.title }}</h3>
        <p v-if="confirmState.message" class="cf-msg">{{ confirmState.message }}</p>
        <div class="cf-actions">
          <button v-if="!confirmState.notice" type="button" class="btn" @click="resolveConfirm(false)">{{ confirmState.cancelText }}</button>
          <button v-if="confirmState.otherText" type="button" class="btn" @click="resolveConfirm('other')">{{ confirmState.otherText }}</button>
          <button
            ref="okRef"
            type="button"
            class="btn"
            :class="confirmState.danger ? 'danger-solid' : 'primary'"
            @click="resolveConfirm(true)"
          >{{ confirmState.confirmText }}</button>
        </div>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.cf-backdrop {
  position: fixed;
  inset: 0;
  z-index: 100;
  background: var(--c-backdrop);
  backdrop-filter: blur(6px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
}
.cf-card {
  width: min(360px, 92vw);
  padding: 22px 22px 18px;
  border-radius: var(--r-xl);
  background: var(--c-dialog);
  border: 1px solid var(--c-border-strong);
  box-shadow: var(--shadow-dialog);
  color: var(--c-text);
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
}
.cf-icon {
  width: 44px;
  height: 44px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--c-accent-soft);
  color: var(--c-accent-text);
}
.cf-icon.danger { background: var(--c-danger-soft); color: var(--c-danger-text); }
/* Long names wrap and are never cut: you must see what you confirm. */
.cf-title { max-width: 100%; font-size: var(--fs-lg); font-weight: 600; line-height: 1.4; overflow-wrap: anywhere; }
.cf-msg {
  font-size: 13px;
  line-height: 1.5;
  color: var(--c-text-2);
  max-width: 100%;
  overflow-wrap: anywhere;
  white-space: pre-line;
}
.cf-actions {
  width: 100%;
  display: grid;
  grid-auto-flow: column;
  grid-auto-columns: 1fr;
  gap: 10px;
  margin-top: 8px;
}
.cf-actions .btn { padding: 9px 12px; font-size: var(--fs-md); }

.cf-enter-active, .cf-leave-active { transition: opacity 0.15s ease; }
.cf-enter-active .cf-card, .cf-leave-active .cf-card { transition: transform 0.15s ease; }
.cf-enter-from, .cf-leave-to { opacity: 0; }
.cf-enter-from .cf-card, .cf-leave-to .cf-card { transform: scale(0.96); }
</style>
