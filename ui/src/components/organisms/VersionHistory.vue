<script setup lang="ts">
import type { DeckVersion } from '../../api/client'
import { useI18n } from '../../i18n'
import AppHeading from '../atoms/AppHeading.vue'

// A deck's versions, newest first as the API lists them. Each row is one
// large link to that version's page, with when it was published, by whom
// (left out signed out, when the API names no one), which version a
// rollback brought back, and a mark on the latest. current is the number
// of the version on the page; its row is aria-current.
defineProps<{ deckId: string; versions: DeckVersion[]; current: number }>()
const { locale, t } = useI18n()

const dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })

function format(at: string): string {
  const d = new Date(at)
  return Number.isNaN(d.getTime()) ? at : dateFormat.format(d)
}

function path(deckId: string, n: number): string {
  return `/decks/${encodeURIComponent(deckId)}/versions/${n}`
}
</script>

<template>
  <section class="version-history" aria-labelledby="version-history-title">
    <AppHeading id="version-history-title" :level="2" size="xl">{{ t('deck.versions.title') }}</AppHeading>
    <ol class="rows">
      <li v-for="v in versions" :key="v.version">
        <RouterLink
          :to="path(deckId, v.version)"
          class="row"
          :aria-current="v.version === current ? 'page' : undefined"
        >
          <span class="head">
            <span class="number">{{ t('deck.version.number', { n: v.version }) }}</span>
            <span v-if="v.latest" class="latest">{{ t('deck.version.latest') }}</span>
          </span>
          <span class="meta">
            <time :datetime="v.publishedAt">{{ format(v.publishedAt) }}</time>
            <span v-if="v.publishedBy" class="by">{{ t('deck.version.by', { user: v.publishedBy }) }}</span>
            <span v-if="v.restoredFrom" class="restored">
              {{ t('deck.version.restoredFrom', { n: v.restoredFrom }) }}
            </span>
          </span>
        </RouterLink>
      </li>
    </ol>
  </section>
</template>

<style scoped>
.version-history {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}
.rows {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}
.row {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  min-height: var(--touch-min);
  padding: var(--space-3) var(--space-4);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  background: var(--color-surface);
  color: var(--color-text);
  text-decoration: none;
  transition:
    background-color var(--duration-fast) var(--ease-out),
    border-color var(--duration-fast) var(--ease-out);
}
.row:hover {
  border-color: var(--color-border-strong);
  background: var(--color-surface-raised);
}
.row:focus-visible {
  outline: 2px solid var(--color-accent);
  outline-offset: 2px;
}
.row[aria-current='page'] {
  border-color: var(--color-accent);
  box-shadow: inset 3px 0 0 var(--color-accent);
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2) var(--space-3);
}
.number {
  font-size: var(--text-lg);
  font-weight: var(--weight-bold);
  line-height: var(--leading-tight);
}
.latest {
  padding: 0.125rem var(--space-3);
  border-radius: var(--radius-full);
  background: color-mix(in srgb, var(--color-accent) 14%, var(--color-surface));
  color: var(--color-accent);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
}
.meta {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1) var(--space-4);
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  line-height: 1.5;
  overflow-wrap: anywhere;
}
</style>
