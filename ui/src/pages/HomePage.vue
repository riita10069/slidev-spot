<script setup lang="ts">
<<<<<<< HEAD
import { onMounted, ref } from 'vue'
=======
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router'
>>>>>>> origin/main
import { api, type Deck } from '../api/client'
import AppButton from '../components/atoms/AppButton.vue'
import AppHeading from '../components/atoms/AppHeading.vue'
import FormError from '../components/atoms/FormError.vue'
import EmptyState from '../components/molecules/EmptyState.vue'
<<<<<<< HEAD
import PublishCommands from '../components/molecules/PublishCommands.vue'
=======
import SearchField from '../components/molecules/SearchField.vue'
>>>>>>> origin/main
import UserMenu from '../components/molecules/UserMenu.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import DeckGrid from '../components/organisms/DeckGrid.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'
import { currentUser, useSignOut } from '../session'

// The README section that explains the CLI.
const publishDocs = 'https://github.com/riita10069/slidev-spot#publishing-with-the-cli'
const origin = window.location.origin

// How long typing pauses before the search runs.
const typingDelay = 200

const { t } = useI18n()
const { signingOut, signOutFailed, signOut } = useSignOut()

// The empty state appears only once the list has come back empty, never
// while it loads or after it failed. After the first answer a new search
// keeps the cards it has (dimmed) until its own answer comes, so the grid
// does not flash on every word.
const state = ref<'loading' | 'failed' | 'ready'>('loading')
const refreshing = ref(false)
const decks = ref<Deck[]>([])

// The address is the source of truth: /?q=... searches and /?tag=... shows
// the decks with a tag (both AND together), so Back from a deck brings the
// same results again.
const route = useRoute()
const router = useRouter()
const queryText = (v: unknown) => (typeof v === 'string' ? v.trim() : '')
const q = computed(() => queryText(route.query.q))
const tag = computed(() => queryText(route.query.tag))
const filtered = computed(() => q.value !== '' || tag.value !== '')

// Only the latest load may fill the page, when the query changes before an
// answer comes.
let loads = 0

async function load() {
  const n = ++loads
  if (state.value === 'ready') refreshing.value = true
  else state.value = 'loading'
  try {
    const found = filtered.value ? await api.searchDecks({ q: q.value, tag: tag.value }) : await api.listDecks()
    if (n !== loads) return
    decks.value = found
    state.value = 'ready'
  } catch {
    if (n === loads) state.value = 'failed'
  } finally {
    if (n === loads) refreshing.value = false
  }
}

<<<<<<< HEAD
onMounted(load)
=======
watch([q, tag], load, { immediate: true })

// The search box follows the address, and typing writes it back after a
// pause; Enter and clear write it at once. asked is the words last sent to
// the address, which may still be on its way there: clearing the box while
// a search navigates must replace that search, not compare with the old
// address and keep it.
const text = ref(q.value)
let asked = q.value
let asks = 0
let timer: ReturnType<typeof setTimeout> | undefined

function cancelTyping() {
  clearTimeout(timer)
  timer = undefined
}

function apply(value: string) {
  cancelTyping()
  const next = value.trim()
  if (next === asked) return
  asked = next
  const n = ++asks
  const query: LocationQueryRaw = { ...route.query }
  delete query.q
  if (next) query.q = next
  // A navigation that did not land (the session ran out) leaves the address
  // as it was.
  void router.replace({ path: '/', query }).then(() => {
    if (n === asks) asked = q.value
  })
}

watch(
  text,
  (value) => {
    cancelTyping()
    if (value.trim() !== asked) timer = setTimeout(() => apply(text.value), typingDelay)
  },
  { flush: 'sync' },
)

// A change from elsewhere (a tag link, Back) shows in the box, unless the
// person is still typing over it. Trailing spaces they typed stay.
watch(q, (value) => {
  if (value === asked) return
  asked = value
  if (timer === undefined && text.value.trim() !== value) text.value = value
})

// Keeps the search when the tag filter goes away.
const showAll = computed(() => router.resolve({ path: '/', query: q.value ? { q: q.value } : {} }).fullPath)

const search = ref<InstanceType<typeof SearchField> | null>(null)
const grid = ref<InstanceType<typeof DeckGrid> | null>(null)

// ArrowDown in the box moves to the first result, if there is one.
function toResults() {
  grid.value?.focusFirst()
}

// "/" anywhere on the page, outside a text field, goes to the search box.
function isTextField(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  if (el.isContentEditable) return true
  if (el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) return true
  if (!(el instanceof HTMLInputElement)) return false
  return !['button', 'checkbox', 'radio', 'submit', 'reset', 'file', 'range', 'color', 'image'].includes(el.type)
}

function onKeydown(e: KeyboardEvent) {
  if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey || e.isComposing || e.defaultPrevented) return
  if (isTextField(e.target) || isTextField(document.activeElement)) return
  e.preventDefault()
  search.value?.focus()
}

// How to publish a first deck to this server: with the CLI it serves, run
// in the deck's folder.
const commands = computed(() => [
  `export SLIDEV_SPOT_URL=${window.location.origin} SLIDEV_SPOT_TOKEN=$TOKEN`,
  `npx ${window.location.origin}/cli/slidev-spot.tgz publish .`,
])

onMounted(() => document.addEventListener('keydown', onKeydown))
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKeydown)
  cancelTyping()
})
>>>>>>> origin/main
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
    <SearchField ref="search" v-model="text" class="search" @submit="apply" @clear="apply('')" @next="toResults" />
    <div v-if="tag" class="filter">
      <AppHeading :level="2" size="xl" class="filter-title">{{ t('tags.heading', { tag }) }}</AppHeading>
      <AppButton variant="secondary" :to="showAll" class="show-all">{{ t('tags.showAll') }}</AppButton>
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
    <EmptyState
      v-else-if="filtered && decks.length === 0"
      class="results not-found"
      :class="{ refreshing }"
      :title="t('search.empty.title')"
      :description="t('search.empty.description')"
    />
    <EmptyState
      v-else-if="decks.length === 0"
      :title="t('home.empty.title')"
      :description="t('home.empty.description')"
    >
      <template #commands>
        <PublishCommands :origin="origin" />
      </template>
      <AppButton to="/settings" class="token-link">{{ t('home.empty.token') }}</AppButton>
      <AppButton :href="publishDocs" variant="secondary" class="docs-link" target="_blank" rel="noopener">
        {{ t('home.empty.docs') }}
      </AppButton>
    </EmptyState>
    <DeckGrid
      v-else
      ref="grid"
      class="results"
      :class="{ refreshing }"
      :decks="decks"
      :aria-busy="refreshing || undefined"
    />
  </PageLayout>
</template>

<style scoped>
.notice {
  margin-bottom: var(--space-5);
}
.title {
  margin-bottom: var(--space-5);
}
.search {
  max-width: 44rem;
  margin-bottom: var(--space-6);
}
/* A new search is on its way: the old answer fades back a little. */
.results {
  transition: opacity var(--duration-base) var(--ease-out);
}
.results.refreshing {
  opacity: 0.55;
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
