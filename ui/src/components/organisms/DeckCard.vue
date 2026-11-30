<script setup lang="ts">
import type { Deck } from '../../api/client'
import { useI18n } from '../../i18n'

// One deck in the home grid: a 16:9 preview with the title in large type
// (no iframe: a list of live decks would be slow and run every deck's
// script), then the name and when it was last published. The whole card opens the
// deck page.
const props = defineProps<{ deck: Deck }>()
const { locale, t } = useI18n()

const dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' })

function updated(): string {
  const at = new Date(props.deck.updatedAt)
  return Number.isNaN(at.getTime()) ? props.deck.updatedAt : dateFormat.format(at)
}
</script>

<template>
  <RouterLink class="deck-card" :to="`/decks/${encodeURIComponent(deck.id)}`">
    <span class="preview">
      <span class="mark" aria-hidden="true" />
      <span class="title">{{ deck.title }}</span>
    </span>
    <span class="meta">
      <span class="name">{{ deck.name }}</span>
      <time class="updated" :datetime="deck.updatedAt">{{ t('deck.updated', { date: updated() }) }}</time>
    </span>
  </RouterLink>
</template>

<style scoped>
.deck-card {
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow: hidden;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  background: var(--color-surface);
  box-shadow: var(--shadow-raised);
  color: var(--color-text);
  text-decoration: none;
  transition:
    transform var(--duration-base) var(--ease-out),
    border-color var(--duration-base) var(--ease-out);
}
.deck-card:hover {
  border-color: var(--color-border-strong);
  transform: translateY(-2px);
}
.deck-card:active {
  transform: translateY(0) scale(0.99);
}
.deck-card:focus-visible {
  outline: 3px solid var(--color-accent);
  outline-offset: 3px;
}
.preview {
  position: relative;
  display: flex;
  align-items: flex-end;
  aspect-ratio: 16 / 9;
  padding: var(--space-5);
  border-bottom: 1px solid var(--color-border);
  background:
    radial-gradient(120% 90% at 100% 0%, color-mix(in srgb, var(--color-accent) 16%, transparent), transparent 60%),
    var(--color-surface-raised);
  overflow: hidden;
}
.title {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 3;
  line-clamp: 3;
  overflow: hidden;
  font-size: var(--text-xl);
  font-weight: var(--weight-bold);
  line-height: var(--leading-tight);
  letter-spacing: -0.015em;
  overflow-wrap: anywhere;
}
.mark {
  position: absolute;
  top: var(--space-5);
  left: var(--space-5);
  width: 2.5rem;
  height: 0.375rem;
  border-radius: var(--radius-full);
  background: var(--color-accent);
}
.meta {
  display: flex;
  flex: 1;
  /* Name above the date on every card, so cards in a row match instead of
     wrapping only where the name happens to be long. */
  flex-direction: column;
  gap: var(--space-1);
  min-width: 0;
  padding: var(--space-4) var(--space-5);
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  line-height: 1.5;
}
.name {
  color: var(--color-text-muted);
  font-family: var(--font-mono);
  overflow-wrap: anywhere;
}
</style>
