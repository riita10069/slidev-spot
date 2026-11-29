<script setup lang="ts">
// A large checkbox with its label; the whole row is the touch target.
defineProps<{ id: string; label: string }>()
const model = defineModel<boolean>({ default: false })
</script>

<template>
  <label class="app-checkbox" :for="id">
    <input :id="id" v-model="model" class="box" type="checkbox" />
    <span class="label">{{ label }}</span>
  </label>
</template>

<style scoped>
.app-checkbox {
  display: flex;
  align-items: center;
  gap: var(--space-3);
  min-height: var(--touch-min);
  cursor: pointer;
}
.box {
  flex: none;
  appearance: none;
  display: inline-grid;
  place-items: center;
  width: 1.5rem;
  height: 1.5rem;
  margin: 0;
  border: 1.5px solid var(--color-border-strong);
  border-radius: 0.4rem;
  background: var(--color-surface);
  cursor: pointer;
  transition:
    background-color var(--duration-fast) var(--ease-out),
    border-color var(--duration-fast) var(--ease-out);
}
.box::after {
  content: '';
  width: 0.45rem;
  height: 0.8rem;
  margin-top: -0.15rem;
  border: solid var(--color-surface);
  border-width: 0 2.5px 2.5px 0;
  transform: rotate(45deg) scale(0);
  transition: transform var(--duration-fast) var(--ease-out);
}
.box:hover {
  border-color: var(--color-text-subtle);
}
.box:checked {
  border-color: var(--color-accent);
  background: var(--color-accent);
}
.box:checked::after {
  transform: rotate(45deg) scale(1);
}
.label {
  color: var(--color-text);
  font-weight: var(--weight-medium);
  line-height: 1.4;
}
</style>
