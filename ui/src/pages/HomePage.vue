<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api, type Deck } from '../api/client'
import AppButton from '../components/atoms/AppButton.vue'
import AppHeading from '../components/atoms/AppHeading.vue'
import FormError from '../components/atoms/FormError.vue'
import EmptyState from '../components/molecules/EmptyState.vue'
import UserMenu from '../components/molecules/UserMenu.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import DeckGrid from '../components/organisms/DeckGrid.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'
import { currentUser, useSignOut } from '../session'

// The README section that explains the publish API.
const publishDocs = 'https://github.com/riita10069/slidev-spot#publishing-decks'

const { t } = useI18n()
const { signingOut, signOutFailed, signOut } = useSignOut()

// The empty state appears only once the list has come back empty, never
// while it loads or after it failed.
const state = ref<'loading' | 'failed' | 'ready'>('loading')
const decks = ref<Deck[]>([])

// A tag link (/?tag=...) shows only the decks with that tag.
const route = useRoute()
const tag = computed(() => (typeof route.query.tag === 'string' ? route.query.tag.trim() : ''))

// Only the latest load may fill the page, when the tag changes before an
// answer comes.
let loads = 0

async function load() {
  const n = ++loads
  state.value = 'loading'
  try {
    const found = tag.value ? await api.searchDecks({ tag: tag.value }) : await api.listDecks()
    if (n !== loads) return
    decks.value = found
    state.value = 'ready'
  } catch {
    if (n === loads) state.value = 'failed'
  }
}

watch(tag, load, { immediate: true })

// How to publish a first deck to this server.
const commands = computed(() => [
  'tar -czf dist.tgz -C dist .',
  `curl -H "Authorization: Bearer $TOKEN" -F name=my-deck -F slides=@slides.md -F dist=@dist.tgz ${window.location.origin}/api/decks`,
])
</script>

<template>
  <PageLayout>
    <template #header>
      <AppHeader>
        <UserMenu
          v-if="currentUser"
          :username="currentUser.username"
          :is-admin="currentUser.role === 'admin'"
          :pending="signingOut"
          @sign-out="signOut"
        />
      </AppHeader>
    </template>
    <FormError v-if="signOutFailed" class="notice">{{ t('session.signOutFailed') }}</FormError>
    <AppHeading :level="1" size="3xl" class="title">{{ t('home.title') }}</AppHeading>
    <div v-if="tag" class="filter">
      <AppHeading :level="2" size="xl" class="filter-title">{{ t('tags.heading', { tag }) }}</AppHeading>
      <AppButton variant="secondary" to="/" class="show-all">{{ t('tags.showAll') }}</AppButton>
    </div>
    <div v-if="state === 'loading'" class="loading">
      <p class="loading-text" role="status">{{ t('home.loading') }}</p>
      <ul class="placeholders" aria-hidden="true">
        <li v-for="n in 3" :key="n" class="placeholder">
          <span class="placeholder-preview" />
          <span class="placeholder-line" />
          <span class="placeholder-line short" />
        </li>
      </ul>
    </div>
    <div v-else-if="state === 'failed'" class="failed">
      <FormError>{{ t('home.failed') }}</FormError>
      <AppButton variant="secondary" class="retry" @click="load">{{ t('home.retry') }}</AppButton>
    </div>
    <EmptyState v-else-if="tag && decks.length === 0" class="not-found" :title="t('search.empty.title')" />
    <EmptyState
      v-else-if="decks.length === 0"
      :title="t('home.empty.title')"
      :description="t('home.empty.description')"
      :commands="commands"
    >
      <AppButton to="/settings" class="token-link">{{ t('home.empty.token') }}</AppButton>
      <AppButton :href="publishDocs" variant="secondary" class="docs-link" target="_blank" rel="noopener">
        {{ t('home.empty.docs') }}
      </AppButton>
    </EmptyState>
    <DeckGrid v-else :decks="decks" />
  </PageLayout>
</template>

<style scoped>
.notice {
  margin-bottom: var(--space-5);
}
.title {
  margin-bottom: var(--space-6);
}
.filter {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-4);
  margin-bottom: var(--space-5);
}
.filter-title {
  min-width: 0;
  overflow-wrap: anywhere;
}
.loading-text {
  margin-bottom: var(--space-4);
  color: var(--color-text-subtle);
}
/* The grid's shape without content, so the cards do not jump in. */
.placeholders {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 19rem), 1fr));
  gap: var(--space-5);
  margin: 0;
  padding: 0;
  list-style: none;
}
.placeholder {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding-bottom: var(--space-5);
  overflow: hidden;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  background: var(--color-surface);
}
.placeholder-preview {
  aspect-ratio: 16 / 9;
  margin-bottom: var(--space-2);
  background: var(--color-surface-raised);
}
.placeholder-line {
  height: 0.875rem;
  margin: 0 var(--space-5);
  border-radius: var(--radius-full);
  background: var(--color-surface-raised);
}
.placeholder-line.short {
  width: 40%;
}
.failed {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-4);
}
</style>
