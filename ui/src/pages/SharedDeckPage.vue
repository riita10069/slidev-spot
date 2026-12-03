<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, ApiError, type SharedDeck } from '../api/client'
import AppButton from '../components/atoms/AppButton.vue'
import AppHeading from '../components/atoms/AppHeading.vue'
import FormError from '../components/atoms/FormError.vue'
import TagList from '../components/molecules/TagList.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import DeckFrame from '../components/organisms/DeckFrame.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'
import { useViewRecording } from '../views'

// The deck a share link opens, signed in or not: the link is the
// credential, so the page asks for nobody's session, only
// /api/shared/<token>, and shows only the deck (brand mark, title, frame,
// tags), with no user menu, way back, search or list. An unknown, expired
// or revoked link is one message that says nothing about the deck. Every
// visit asks again, for a fresh frameUrl.
const props = defineProps<{ token: string }>()
const { locale, t } = useI18n()

const state = ref<'loading' | 'ready' | 'notFound' | 'failed'>('loading')
const deck = ref<SharedDeck | null>(null)
const dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })

const expires = computed(() => {
  const at = new Date(deck.value?.expiresAt ?? '')
  return Number.isNaN(at.getTime()) ? (deck.value?.expiresAt ?? '') : dateFormat.format(at)
})

let loads = 0

async function load() {
  const mine = ++loads
  state.value = 'loading'
  try {
    const d = await api.getShared(props.token)
    if (mine !== loads) return
    deck.value = d
    state.value = 'ready'
  } catch (err) {
    if (mine !== loads) return
    deck.value = null
    state.value = err instanceof ApiError && err.status === 404 ? 'notFound' : 'failed'
  }
}

watch(() => props.token, load, { immediate: true })

// Each load that shows the deck is one view, from the first page.
useViewRecording(() => (state.value === 'ready' && deck.value ? { key: deck.value.viewKey, page: 1 } : undefined))
</script>

<template>
  <PageLayout>
    <template #header>
      <AppHeader />
    </template>
    <template v-if="state === 'ready' && deck">
      <DeckFrame :key="deck.frameUrl" :src="deck.frameUrl" :title="deck.title">
        <template #heading>
          <AppHeading :level="1" size="2xl" class="title">{{ deck.title }}</AppHeading>
          <p class="expires">
            <time :datetime="deck.expiresAt">{{ t('shared.expires', { date: expires }) }}</time>
          </p>
        </template>
      </DeckFrame>
      <TagList :tags="deck.tags" plain class="tags" />
    </template>
    <p v-else-if="state === 'loading'" class="loading" role="status">{{ t('deck.loading') }}</p>
    <section v-else-if="state === 'notFound'" class="missing">
      <AppHeading :level="1" size="2xl">{{ t('shared.notFound') }}</AppHeading>
    </section>
    <div v-else class="failed">
      <FormError>{{ t('deck.failed') }}</FormError>
      <AppButton variant="secondary" class="retry" @click="load">{{ t('deck.retry') }}</AppButton>
    </div>
  </PageLayout>
</template>

<style scoped>
.title {
  overflow-wrap: anywhere;
}
.expires {
  margin-top: var(--space-1);
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  line-height: 1.5;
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
.failed {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-4);
}
</style>
