<script setup lang="ts">
withDefaults(
  defineProps<{
    level?: 1 | 2 | 3
    size?: 'lg' | 'xl' | '2xl' | '3xl'
  }>(),
  { level: 2, size: 'xl' },
)
</script>

<template>
  <component :is="`h${level}`" class="app-heading" :class="`size-${size}`">
    <slot />
  </component>
</template>

<style scoped>
.app-heading {
  color: var(--color-text);
  font-weight: var(--weight-bold);
  line-height: var(--leading-tight);
  letter-spacing: -0.015em;
  text-wrap: balance;
}
.size-lg {
  font-size: var(--text-lg);
}
.size-xl {
  font-size: var(--text-xl);
}
.size-2xl {
  font-size: var(--text-2xl);
}
.size-3xl {
  font-size: var(--text-3xl);
  letter-spacing: -0.025em;
}
</style>
