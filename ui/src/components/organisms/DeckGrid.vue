<script setup lang="ts">
import { computed } from 'vue'
import type { Deck } from '../../api/client'
import DeckCard from './DeckCard.vue'

// The signed-in user's decks as a grid of cards, the newest first. The API
// already lists them that way, to the millisecond; updatedAt has only
// seconds, so the sort is stable and keeps the API's order within a second.
const props = defineProps<{ decks: Deck[] }>()

const sorted = computed(() => [...props.decks].sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt)))
</script>

<template>
  <ul class="deck-grid">
    <li v-for="deck in sorted" :key="deck.id" class="item">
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
