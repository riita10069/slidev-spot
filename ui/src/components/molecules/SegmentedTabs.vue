<script setup lang="ts" generic="T extends string">
// A row of large tabs that shows one panel at a time. Each tab is
// `${idPrefix}-tab-${value}` and controls `${idPrefix}-panel-${value}`;
// the arrow keys move between tabs.
const props = defineProps<{ tabs: { value: T; label: string }[]; label: string; idPrefix: string }>()
const model = defineModel<T>({ required: true })

function move(from: number, by: number, el: EventTarget | null) {
  const n = props.tabs.length
  const next = props.tabs[(from + by + n) % n]!
  model.value = next.value
  const list = (el as HTMLElement | null)?.closest('[role="tablist"]')
  list?.querySelector<HTMLElement>(`#${props.idPrefix}-tab-${next.value}`)?.focus()
}
</script>

<template>
  <div class="segmented-tabs" role="tablist" :aria-label="label">
    <button
      v-for="(tab, i) in tabs"
      :id="`${idPrefix}-tab-${tab.value}`"
      :key="tab.value"
      class="tab"
      type="button"
      role="tab"
      :aria-selected="model === tab.value"
      :aria-controls="`${idPrefix}-panel-${tab.value}`"
      :tabindex="model === tab.value ? 0 : -1"
      @click="model = tab.value"
      @keydown.right.prevent="move(i, 1, $event.target)"
      @keydown.left.prevent="move(i, -1, $event.target)"
    >
      {{ tab.label }}
    </button>
  </div>
</template>

<style scoped>
.segmented-tabs {
  display: inline-flex;
  gap: var(--space-1);
  max-width: 100%;
  padding: var(--space-1);
  border-radius: var(--radius-full);
  background: var(--color-surface-raised);
}
.tab {
  flex: 1 1 auto;
  min-width: 7rem;
  min-height: var(--control-height);
  padding: 0 var(--space-5);
  border: 0;
  border-radius: var(--radius-full);
  background: transparent;
  color: var(--color-text-muted);
  font-weight: var(--weight-medium);
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--duration-base) var(--ease-out),
    color var(--duration-base) var(--ease-out),
    box-shadow var(--duration-base) var(--ease-out);
}
.tab:hover {
  color: var(--color-text);
}
.tab[aria-selected='true'] {
  background: var(--color-surface-selected);
  color: var(--color-text);
  box-shadow: var(--shadow-raised);
}
/* On a phone the tabs share the row: a label never breaks, so they give up
   their minimum width and some padding instead. */
@media (max-width: 40rem) {
  .tab {
    min-width: 0;
    padding: 0 var(--space-3);
  }
}
</style>
