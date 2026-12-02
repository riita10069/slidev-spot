<script setup lang="ts">
import type { Deck } from '../../api/client'
import { useI18n } from '../../i18n'
import TagList from '../molecules/TagList.vue'

// One deck in the home grid: a 16:9 preview with the title in large type
// (no iframe: a list of live decks would be slow and run every deck's
// script), then the name, when it was last published, the search snippet
// and the tags. The preview is the deck's link and its ::after stretches
// over the whole card, so a click anywhere opens the deck page; the tags
// are their own links on top of it (a link may not hold another).
const props = defineProps<{ deck: Deck }>()
const { locale, t } = useI18n()

const dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' })

function updated(): string {
  const at = new Date(props.deck.updatedAt)
  return Number.isNaN(at.getTime()) ? props.deck.updatedAt : dateFormat.format(at)
}
</script>

<template>
  <article class="deck-card">
    <RouterLink class="deck-link" :to="`/decks/${encodeURIComponent(deck.id)}`">
      <span class="mark" aria-hidden="true" />
      <span class="title">{{ deck.title }}</span>
    </RouterLink>
    <div class="meta">
      <span class="name">{{ deck.name }}</span>
      <time class="updated" :datetime="deck.updatedAt">{{ t('deck.updated', { date: updated() }) }}</time>
      <p v-if="deck.snippet" class="snippet">{{ deck.snippet }}</p>
    </div>
    <TagList v-if="deck.tags.length > 0" class="tags" :tags="deck.tags" />
  </article>
</template>

<style scoped>
.deck-card {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow: hidden;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  background: var(--color-surface);
  box-shadow: var(--shadow-raised);
  color: var(--color-text);
  transition:
    transform var(--duration-base) var(--ease-out),
    border-color var(--duration-base) var(--ease-out);
}
.deck-card:hover {
  border-color: var(--color-border-strong);
  transform: translateY(-2px);
}
.deck-card:has(.deck-link:active) {
  transform: translateY(0) scale(0.99);
}
/* The card shows the link's focus: an outline on the link itself would be
   cut by the card's rounded overflow. */
.deck-card:has(.deck-link:focus-visible) {
  outline: 3px solid var(--color-accent);
  outline-offset: 3px;
}
.deck-link {
  display: flex;
  align-items: flex-end;
  aspect-ratio: 16 / 9;
  padding: var(--space-5);
  border-bottom: 1px solid var(--color-border);
  background:
    radial-gradient(120% 90% at 100% 0%, color-mix(in srgb, var(--color-accent) 16%, transparent), transparent 60%),
    var(--color-surface-raised);
  color: inherit;
  text-decoration: none;
}
.deck-link:focus-visible {
  outline: none;
}
/* Without :has the link shows its own focus, inside the card's edge. */
@supports not selector(:has(a)) {
  .deck-link:focus-visible {
    outline: 3px solid var(--color-accent);
    outline-offset: -3px;
  }
}
.deck-link::after {
  content: '';
  position: absolute;
  inset: 0;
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
.snippet {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 3;
  line-clamp: 3;
  overflow: hidden;
  margin: var(--space-2) 0 0;
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  line-height: var(--leading-normal);
  overflow-wrap: anywhere;
  white-space: pre-line;
}
/* Above the deck link's overlay, so each tag is its own target. */
.tags {
  position: relative;
  z-index: 1;
  padding: 0 var(--space-5) var(--space-5);
}
</style>
