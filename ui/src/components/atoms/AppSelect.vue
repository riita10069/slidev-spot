<script setup lang="ts">
// A large native select, the same size as AppInput. Native attributes (id,
// aria-*, disabled) go to the <select>; the wrapper only draws the arrow.
defineOptions({ inheritAttrs: false })
defineProps<{ options: { value: string; label: string }[]; placeholder?: string }>()
const model = defineModel<string>({ default: '' })
</script>

<template>
  <span class="app-select">
    <select v-model="model" class="select" v-bind="$attrs">
      <option v-if="placeholder" value="" disabled>{{ placeholder }}</option>
      <option v-for="o in options" :key="o.value" :value="o.value">{{ o.label }}</option>
    </select>
    <svg class="arrow" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
      <path d="M5.5 8l4.5 4.5L14.5 8" />
    </svg>
  </span>
</template>

<style scoped>
.app-select {
  position: relative;
  display: block;
  min-width: 0;
}
.select {
  appearance: none;
  display: block;
  width: 100%;
  min-height: var(--control-height);
  padding: 0 calc(var(--space-4) + 1.5rem) 0 var(--space-4);
  border: 1px solid var(--color-border-strong);
  border-radius: var(--radius-md);
  background: var(--color-surface);
  color: var(--color-text);
  font: inherit;
  font-size: var(--text-md);
  text-overflow: ellipsis;
  cursor: pointer;
  transition:
    border-color var(--duration-fast) var(--ease-out),
    box-shadow var(--duration-fast) var(--ease-out);
}
.select:hover:not(:disabled) {
  border-color: var(--color-text-subtle);
}
.select:focus-visible {
  outline: none;
  border-color: var(--color-accent);
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--color-accent) 22%, transparent);
}
.select:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
.arrow {
  position: absolute;
  top: 50%;
  right: var(--space-4);
  width: 1.25rem;
  height: 1.25rem;
  transform: translateY(-50%);
  fill: none;
  stroke: var(--color-text-subtle);
  stroke-width: 1.75;
  stroke-linecap: round;
  stroke-linejoin: round;
  pointer-events: none;
}
</style>
