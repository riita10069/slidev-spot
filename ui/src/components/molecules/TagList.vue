<script setup lang="ts">
import { RouterLink, useRoute } from 'vue-router'
import { useI18n } from '../../i18n'

// A deck's tags as large pills; each opens Home with the decks that have
// that tag. Nothing is shown for no tags. RouterLink would mark every tag
// as the current page on Home, since it ignores the query; only the tag
// Home is filtered by is current. A plain list only shows the tags, for a
// visitor who has no Home to go to (a share link, a public deck signed out).
defineProps<{ tags: string[]; plain?: boolean }>()
const { t } = useI18n()
const route = useRoute()

function current(tag: string): 'page' | undefined {
  return route.path === '/' && route.query.tag === tag ? 'page' : undefined
}
</script>

<template>
  <ul v-if="tags.length > 0" class="tag-list" :aria-label="t('tags.label')">
    <li v-for="tag in tags" :key="tag" class="item">
      <span v-if="plain" class="tag plain">{{ tag }}</span>
      <RouterLink v-else v-slot="{ href, navigate }" :to="{ path: '/', query: { tag } }" custom>
        <a class="tag" :href="href" :aria-current="current(tag)" @click="navigate">{{ tag }}</a>
      </RouterLink>
    </li>
  </ul>
</template>

<style scoped>
.tag-list {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}
.item {
  min-width: 0;
  max-width: 100%;
}
.tag {
  display: inline-flex;
  align-items: center;
  max-width: 100%;
  min-height: var(--touch-min);
  padding: 0 var(--space-4);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-full);
  background: var(--color-surface-raised);
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  line-height: 1.3;
  text-decoration: none;
  overflow-wrap: anywhere;
  transition:
    border-color var(--duration-fast) var(--ease-out),
    color var(--duration-fast) var(--ease-out),
    transform var(--duration-fast) var(--ease-out);
}
/* The tag Home is filtered by: lifted in the neutral ramp, not the accent,
   which stays for hover and focus (the rules below win over this one). */
.tag[aria-current='page'] {
  border-color: var(--color-text-subtle);
  background: var(--color-surface-selected);
  color: var(--color-text);
}
.tag:not(.plain):hover {
  border-color: var(--color-accent);
  color: var(--color-text);
}
.tag:not(.plain):active {
  transform: scale(0.97);
}
.tag:focus-visible {
  outline: 3px solid var(--color-accent);
  outline-offset: 2px;
}
</style>
