<script setup lang="ts">
withDefaults(defineProps<{ size?: number }>(), { size: 32 })
</script>

<template>
  <svg
    class="brand-mark"
    :width="size"
    :height="size"
    viewBox="0 0 32 32"
    aria-hidden="true"
    focusable="false"
  >
    <rect x="3" y="7" width="22" height="16" rx="4" class="back" />
    <rect x="7" y="10" width="22" height="16" rx="4" class="front" />
    <circle cx="18" cy="18" r="3" class="spot" />
  </svg>
</template>

<style scoped>
.brand-mark {
  display: block;
  flex: none;
}
.back {
  fill: var(--color-accent);
  opacity: 0.35;
}
.front {
  fill: var(--color-accent);
}
.spot {
  fill: var(--color-surface);
}
</style>
