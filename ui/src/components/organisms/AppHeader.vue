<script setup lang="ts">
import BrandMark from '../atoms/BrandMark.vue'
</script>

<template>
  <header class="app-header">
    <div class="inner">
      <RouterLink class="brand" to="/">
        <BrandMark :size="32" />
        <span class="name">slidev-spot</span>
      </RouterLink>
      <slot />
    </div>
  </header>
</template>

<style scoped>
.app-header {
  border-bottom: 1px solid var(--color-border);
  background: var(--color-bg);
}
.inner {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: var(--space-3) var(--space-4);
  max-width: var(--content-max);
  min-height: 4.5rem;
  margin: 0 auto;
  padding: var(--space-3) var(--space-6);
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: var(--space-3);
  min-height: var(--touch-min);
  border-radius: var(--radius-sm);
  color: inherit;
  text-decoration: none;
}
.name {
  font-size: var(--text-lg);
  font-weight: var(--weight-bold);
  letter-spacing: -0.01em;
}
@media (max-width: 40rem) {
  .inner {
    padding: var(--space-3) var(--space-4);
  }
}
</style>
