<script setup>
import { computed, ref } from 'vue'
import { closeMenu, menuState, openMenuForAnchor } from '../lib/menu'
import Icon from './Icon.vue'

// ••• button that opens the shared menu (see MenuHost). items: same format as lib/menu.js.
const props = defineProps({
  items: { type: Array, default: () => [] },
  disabled: Boolean,
  title: { type: String, default: '' },
  dot: Boolean, // small badge: something in the menu needs attention
})

const btnRef = ref(null)
const isOpen = computed(() => menuState.open && menuState.anchor === btnRef.value)

function toggle() {
  if (isOpen.value) closeMenu()
  else openMenuForAnchor(btnRef.value, props.items)
}
</script>

<template>
  <button ref="btnRef" type="button" class="am-btn" :class="{ on: isOpen }" :title="title" :disabled="disabled" @click.stop="toggle">
    <Icon name="more" :size="16" />
    <i v-if="dot" class="am-dot"></i>
  </button>
</template>

<style scoped>
.am-btn {
  width: 30px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 9px;
  border: 1px solid rgba(255, 255, 255, 0.16);
  background: rgba(255, 255, 255, 0.07);
  color: rgba(255, 255, 255, 0.85);
  cursor: pointer;
  flex: none;
  position: relative;
}
.am-dot {
  position: absolute;
  top: -3px;
  right: -3px;
  width: 9px;
  height: 9px;
  border-radius: 50%;
  background: var(--c-warn, #f59e0b);
  border: 2px solid #111827;
}
.am-btn:disabled { opacity: 0.5; cursor: default; }
.am-btn:hover:not(:disabled), .am-btn.on { background: rgba(255, 255, 255, 0.15); color: #fff; }
.phone .am-btn { width: 40px; height: 38px; }
</style>
