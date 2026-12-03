<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, ApiError, type Deck, type Visibility } from '../api/client'
import AppButton from '../components/atoms/AppButton.vue'
import AppHeading from '../components/atoms/AppHeading.vue'
import FormError from '../components/atoms/FormError.vue'
import TagList from '../components/molecules/TagList.vue'
import UserMenu from '../components/molecules/UserMenu.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import DeckFrame from '../components/organisms/DeckFrame.vue'
import ShareControl from '../components/organisms/ShareControl.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'
import { currentUser, useSignOut } from '../session'

// One deck, framed. Every visit asks for the deck again, which brings a
// fresh frameUrl: its grant lasts only a minute. Only the deck's owner gets
// Share, next to Full screen (the server says owner false signed out).
// Signed out (a public deck) the page shows only the deck: no user menu, way
// back or tags to Home, which are all for the signed-in.
// With a page (/decks/<id>/<n>), the frame opens the deck at that slide.
const props = defineProps<{ id: string; page?: string }>()
const { t } = useI18n()
const { signingOut, signOutFailed, signOut } = useSignOut()

const state = ref<'loading' | 'ready' | 'notFound' | 'failed'>('loading')
const deck = ref<(Deck & { frameUrl: string }) | null>(null)

// Only the newest load may change the page, when the id changes while one
// is still in flight.
let loads = 0

async function load() {
  const mine = ++loads
  state.value = 'loading'
  try {
    const d = await api.getDeck(props.id)
    if (mine !== loads) return
    deck.value = d
    state.value = 'ready'
  } catch (err) {
    if (mine !== loads) return
    deck.value = null
    state.value = err instanceof ApiError && err.status === 404 ? 'notFound' : 'failed'
  }
}

// Another page of the deck is another visit too.
watch([() => props.id, () => props.page], load, { immediate: true })

// frameSrc is the frame URL at the page: Slidev's route to the slide, /<n>,
// as the path (a deck built with the default routerMode, history) and as the
// hash (routerMode hash, which reads only the hash); the query (the grant)
// stays. A page below 1 or not a number is no page.
const frameSrc = computed(() => {
  if (!deck.value) return ''
  const n = Number(props.page)
  if (!props.page || !Number.isSafeInteger(n) || n < 1) return deck.value.frameUrl
  const url = new URL(deck.value.frameUrl)
  url.pathname = `/${n}`
  url.hash = `/${n}`
  return url.toString()
})

function visibilitySaved(v: Visibility) {
  if (deck.value) deck.value = { ...deck.value, visibility: v }
}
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
    <RouterLink v-if="currentUser" to="/" class="back">
      <svg class="back-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <path d="M12.5 4.5 7 10l5.5 5.5" />
      </svg>
      {{ t('deck.back') }}
    </RouterLink>
    <template v-if="state === 'ready' && deck">
      <DeckFrame :key="frameSrc" :src="frameSrc" :title="deck.title">
        <template #heading>
          <AppHeading :level="1" size="2xl" class="title">{{ deck.title }}</AppHeading>
        </template>
        <template v-if="deck.owner" #actions>
          <ShareControl :deck-id="deck.id" :visibility="deck.visibility" @update:visibility="visibilitySaved" />
        </template>
      </DeckFrame>
      <TagList :tags="deck.tags" :plain="!currentUser" class="tags" />
    </template>
    <p v-else-if="state === 'loading'" class="loading" role="status">{{ t('deck.loading') }}</p>
    <section v-else-if="state === 'notFound'" class="missing" aria-labelledby="deck-missing-title">
      <AppHeading id="deck-missing-title" :level="1" size="2xl">{{ t('deck.notFound.title') }}</AppHeading>
      <p class="missing-text">{{ t('deck.notFound.description') }}</p>
    </section>
    <div v-else class="failed">
      <FormError>{{ t('deck.failed') }}</FormError>
      <AppButton variant="secondary" class="retry" @click="load">{{ t('deck.retry') }}</AppButton>
    </div>
  </PageLayout>
</template>

<style scoped>
.notice {
  margin-bottom: var(--space-5);
}
.back {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  min-height: var(--touch-min);
  margin: calc(-1 * var(--space-4)) 0 var(--space-3) calc(-1 * var(--space-3));
  padding: 0 var(--space-4) 0 var(--space-2);
  border-radius: var(--radius-full);
  color: var(--color-text-muted);
  font-weight: var(--weight-medium);
  text-decoration: none;
  transition:
    background-color var(--duration-fast) var(--ease-out),
    color var(--duration-fast) var(--ease-out);
}
.back:hover {
  background: var(--color-surface-raised);
  color: var(--color-text);
}
.back-icon {
  width: 1.25rem;
  height: 1.25rem;
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.title {
  overflow-wrap: anywhere;
}
.tags {
  margin-top: var(--space-4);
}
.loading {
  color: var(--color-text-subtle);
}
.missing {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
  padding: var(--space-6) 0;
}
.missing-text {
  color: var(--color-text-muted);
  font-size: var(--text-lg);
}
.failed {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-4);
}
</style>
