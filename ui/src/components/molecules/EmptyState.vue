<script setup lang="ts">
import AppHeading from '../atoms/AppHeading.vue'

<<<<<<< HEAD
// The commands slot holds what to run, such as the shell lines to copy; the
// default slot holds links under it.
defineProps<{
  title: string
  description: string
}>()
=======
// commands are shell lines to copy, one snippet each; the default slot
// holds links under them. A short answer (nothing found) has only a title.
withDefaults(
  defineProps<{
    title: string
    description?: string
    commands?: string[]
  }>(),
  { description: '', commands: () => [] },
)
>>>>>>> origin/main
</script>

<template>
  <section class="empty-state" aria-labelledby="empty-state-title">
    <svg class="art" viewBox="0 0 160 112" aria-hidden="true" focusable="false">
      <rect x="8" y="24" width="112" height="72" rx="12" class="sheet back" />
      <rect x="28" y="12" width="112" height="72" rx="12" class="sheet middle" />
      <rect x="44" y="32" width="108" height="72" rx="12" class="sheet front" />
      <rect x="60" y="50" width="48" height="8" rx="4" class="line strong" />
      <rect x="60" y="66" width="72" height="6" rx="3" class="line" />
      <rect x="60" y="80" width="56" height="6" rx="3" class="line" />
      <circle cx="132" cy="54" r="6" class="dot" />
    </svg>
    <AppHeading id="empty-state-title" :level="2" size="2xl">{{ title }}</AppHeading>
<<<<<<< HEAD
    <p class="description">{{ description }}</p>
    <div v-if="$slots.commands" class="commands">
      <slot name="commands" />
=======
    <p v-if="description" class="description">{{ description }}</p>
    <div v-if="commands.length > 0" class="commands">
      <CodeSnippet v-for="command in commands" :key="command" :code="command" />
>>>>>>> origin/main
    </div>
    <div v-if="$slots.default" class="links">
      <slot />
    </div>
  </section>
</template>

<style scoped>
.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--space-5);
  padding: var(--space-9) var(--space-6);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  background: var(--color-surface);
  box-shadow: var(--shadow-raised);
  text-align: center;
}
.art {
  width: 10rem;
  height: auto;
  margin-bottom: var(--space-3);
}
.sheet {
  stroke: var(--color-border-strong);
  stroke-width: 1.5;
}
.back {
  fill: var(--color-surface-raised);
  opacity: 0.6;
}
.middle {
  fill: var(--color-surface-raised);
}
.front {
  fill: var(--color-surface);
}
.line {
  fill: var(--color-border);
}
.line.strong {
  fill: var(--color-border-strong);
}
.dot {
  fill: var(--color-accent);
}
.description {
  max-width: 34rem;
  color: var(--color-text-muted);
  font-size: var(--text-lg);
}
.commands {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  margin-top: var(--space-3);
  width: min(100%, 52rem);
  text-align: left;
}
.links {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: var(--space-3);
}
@media (max-width: 40rem) {
  .empty-state {
    padding: var(--space-8) var(--space-5);
  }
}
</style>
