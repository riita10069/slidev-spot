<script setup lang="ts">
import { ref } from 'vue'
import type { Deck } from '../../api/client'
import DeckCard from './DeckCard.vue'

// Decks as a grid of cards, in the order given: the server orders both the
// list (newest first) and search results. focusFirst() moves focus to the
// first card's link, for ArrowDown from the search box; it says whether
// there was one.
defineProps<{ decks: Deck[] }>()

const list = ref<HTMLUListElement | null>(null)

function focusFirst(): boolean {
  const link = list.value?.querySelector<HTMLAnchorElement>('a.deck-link')
  link?.focus()
  return link != null
}

defineExpose({ focusFirst })
</script>

<template>
  <ul ref="list" class="deck-grid">
    <li v-for="deck in decks" :key="deck.id" class="item">
      <DeckCard :deck="deck" />
    </li>
  </ul>
</template>

<style scoped>
.deck-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 19rem), 1fr));
  gap: var(--space-5);
  margin: 0;
  padding: 0;
  list-style: none;
}
.item {
  min-width: 0;
}
</style>
