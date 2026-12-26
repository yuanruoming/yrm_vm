<script setup>
import { reactive, ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import { confirmDialog } from '../lib/confirm'
import { toast } from '../lib/toast'
import { host } from '../lib/vms'
import BaseModal from './BaseModal.vue'
import FoldersDialog from './FoldersDialog.vue'

const props = defineProps({ open: Boolean, session: Object })
const emit = defineEmits(['close', 'signed-out'])

const changing = ref(false)
const folders = ref(false)
const empty = () => ({ current: '', next: '', confirm: '' })
const form = reactive(empty())
const error = ref('')
const busy = ref(false)
watch(changing, () => {
  Object.assign(form, empty())
  error.value = ''
})

async function save() {
  error.value = ''
  if (form.next.length < 8) return (error.value = 'New password must be at least 8 characters')
  if (form.next !== form.confirm) return (error.value = 'New passwords do not match')
  busy.value = true
  try {
    await apiFetch('/api/auth/password', { method: 'POST', body: JSON.stringify({ currentPassword: form.current, newPassword: form.next }) })
    changing.value = false
    toast.success('Password updated')
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

async function signOut(all) {
  if (all && !(await confirmDialog({
    title: 'Sign out all devices?',
    message: 'Every browser, including this one, will need to sign in again.',
    confirmText: 'Sign Out All',
    danger: true,
  }))) return
  try {
    await apiFetch(all ? '/api/auth/logout-all' : '/api/auth/logout', { method: 'POST' })
  } catch { /* the session may already be gone */ }
  emit('signed-out')
}
</script>
<template>
  <BaseModal :open="props.open" title="Settings" @close="emit('close')">
    <dl class="st">
      <div><dt>YRM VM</dt><dd>{{ session?.version }}</dd></div>
      <div><dt>libvirt</dt><dd>{{ host.libvirt || 'Not connected' }}</dd></div>
      <div><dt>Signed in as</dt><dd>{{ session?.username }}</dd></div>
    </dl>
    <div class="st-buttons">
      <button class="btn" :disabled="!host.libvirt || !!host.error" @click="folders = true">Folders</button>
      <button class="btn" @click="changing = true">Change Password</button>
      <button class="btn" @click="signOut(false)">Sign Out</button>
      <button class="btn danger" @click="signOut(true)">Sign Out All Devices</button>
    </div>
  </BaseModal>
  <FoldersDialog :open="folders" @close="folders = false" />
  <BaseModal :open="changing" title="Change Password" form :error="error" @close="changing = false" @submit="save">
    <input type="text" :value="session?.username" autocomplete="username" hidden />
    <label class="field"><span>Current password</span><input v-model="form.current" class="text-in" type="password" autocomplete="current-password" required /></label>
    <label class="field"><span>New password <em>(at least 8 characters)</em></span><input v-model="form.next" class="text-in" type="password" autocomplete="new-password" required /></label>
    <label class="field"><span>Confirm new password</span><input v-model="form.confirm" class="text-in" type="password" autocomplete="new-password" required /></label>
    <template #footer>
      <button type="button" class="btn" @click="changing = false">Cancel</button>
      <button type="submit" class="btn primary" :class="{ busy }" :disabled="busy">Save</button>
    </template>
  </BaseModal>
</template>
<style scoped>
.st { display: grid; gap: 10px; font-size: var(--fs-md); }
.st div { display: flex; justify-content: space-between; gap: 14px; padding-bottom: 9px; border-bottom: 1px solid var(--c-border); }
.st dt { color: var(--c-text-3); }
.st-buttons { display: grid; gap: 8px; margin: 6px 0 16px; }
</style>
