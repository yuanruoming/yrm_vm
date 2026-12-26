<script setup>
import { computed, ref, watch } from 'vue'
import { apiFetch } from '../lib/api'
import { memory } from '../lib/format'
import BaseModal from './BaseModal.vue'
import PlacePicker from './PlacePicker.vue'

const props = defineProps({ vm: Object })
const emit = defineEmits(['close'])
const place = ref(null)
const picker = ref(null)
const size = ref(null)
const refused = ref('') // it cannot be exported at all
const error = ref('')
const busy = ref(false)

watch(() => props.vm?.id, async (id) => {
  if (!id) return
  place.value = size.value = null
  error.value = refused.value = ''
  try {
    const s = (await apiFetch(`/api/vms/${id}/export`)).size
    if (id === props.vm?.id) size.value = s
  } catch (e) {
    if (id === props.vm?.id) refused.value = e.message
  }
})
const full = computed(() => (place.value?.path && size.value > place.value.free ? `It needs ${memory(size.value)}` : ''))

async function submit() {
  busy.value = true
  error.value = ''
  try {
    await apiFetch(`/api/vms/${props.vm.id}/export`, { method: 'POST', body: JSON.stringify({ path: place.value.path }) })
    picker.value.remember()
    emit('close')
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <BaseModal :open="!!vm" :title="`Export ${vm?.name}`" :width="520" :error="refused || error || full" @close="busy || emit('close')">
    <div class="ex-body"><PlacePicker ref="picker" v-model="place" :disabled="busy" @error="error = $event" /></div>
    <template #footer>
      <span class="ex-size">{{ size === null ? '' : memory(size) }}</span>
      <button type="button" class="btn" :disabled="busy" @click="emit('close')">Cancel</button>
      <button type="button" class="btn primary" :class="{ busy }" :disabled="busy || size === null || !place?.path || !!full" @click="submit">Export Here</button>
    </template>
  </BaseModal>
</template>
<style scoped>
.ex-body { height: 300px; flex: none; display: flex; }
.ex-size { flex: 1; align-self: center; font-size: 13px; color: var(--c-text-3); }
</style>
