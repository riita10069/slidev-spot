<script setup lang="ts">
// A large single-line text input. Native attributes (type, id, name,
// autocomplete, aria-*) fall through to the <input>.
const model = defineModel<string>({ default: '' })
</script>

<template>
  <input v-model="model" class="app-input" />
</template>

<style scoped>
.app-input {
  display: block;
  width: 100%;
  min-height: 3.25rem;
  padding: 0 var(--space-4);
  border: 1px solid var(--color-border-strong);
  border-radius: var(--radius-md);
  background: var(--color-surface);
  color: var(--color-text);
  font: inherit;
  font-size: var(--text-md);
  transition:
    border-color var(--duration-fast) var(--ease-out),
    box-shadow var(--duration-fast) var(--ease-out);
}
.app-input:hover:not(:disabled) {
  border-color: var(--color-text-subtle);
}
.app-input:focus-visible {
  outline: none;
  border-color: var(--color-accent);
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--color-accent) 22%, transparent);
}
.app-input[aria-invalid='true'] {
  border-color: var(--color-error);
}
.app-input:disabled {
  opacity: 0.6;
}
</style>
