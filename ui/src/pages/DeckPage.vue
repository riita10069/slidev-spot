<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api, ApiError, shareErrorKey, type Deck, type DeckVersion, type Visibility } from '../api/client'
import AppButton from '../components/atoms/AppButton.vue'
import AppHeading from '../components/atoms/AppHeading.vue'
import FormError from '../components/atoms/FormError.vue'
import TagList from '../components/molecules/TagList.vue'
import ConfirmButton from '../components/molecules/ConfirmButton.vue'
import UserMenu from '../components/molecules/UserMenu.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import DeckDeleteControl from '../components/organisms/DeckDeleteControl.vue'
import DeckFrame from '../components/organisms/DeckFrame.vue'
import DeckStats from '../components/organisms/DeckStats.vue'
import ShareControl from '../components/organisms/ShareControl.vue'
import VersionHistory from '../components/organisms/VersionHistory.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'
import type { MessageKey } from '../i18n/en'
import { currentUser, useSignOut } from '../session'
import { useViewRecording } from '../views'

// One deck, framed. Every visit asks for the deck again, which brings a
// fresh frameUrl: its grant lasts only a minute. Only the deck's owner gets
// Share and Delete deck, next to Full screen (the server says owner false
// signed out, and still decides who may delete). After a delete the deck
// list replaces this page's history entry, so Back does not return to it
// (an earlier entry of the same deck opens as Deck not found).
// Signed out (a public deck) the page shows only the deck: no user menu, way
// back or tags to Home, which are all for the signed-in.
// With version (/decks/:id/versions/:version) the page shows that version
// of the deck; below the deck is its version history either way. A version
// that is not the latest says so, links to the latest, and offers its
// owner Restore this version, which adds it again as the newest version
// and opens the deck at it.
// Under the history, the deck's owner, and only they, sees its views
// (DeckStats asks for them; nobody else's page ever does).
// With a page (/decks/<id>/<n>), the frame opens the deck at that slide.
const props = defineProps<{ id: string; version?: string; page?: string }>()
const { t } = useI18n()
const router = useRouter()
const { signingOut, signOutFailed, signOut } = useSignOut()

const state = ref<'loading' | 'ready' | 'notFound' | 'failed'>('loading')
const deck = ref<(Deck & { frameUrl: string }) | null>(null)
const versionsState = ref<'loading' | 'ready' | 'failed'>('loading')
const versions = ref<DeckVersion[]>([])
// The versions ("<id>@<n>") with a rollback in flight; the page shows one
// as pending only while that version is on it.
const restoring = reactive(new Set<string>())
const restoringHere = computed(() => !!deck.value && restoring.has(`${deck.value.id}@${deck.value.version}`))
const restoreError = ref<MessageKey | null>(null)

// An older version: the API names a newer latest one.
const old = computed(() => {
  const d = deck.value
  return d?.latestVersion !== undefined && d.version !== d.latestVersion
})

// Only the newest load may change the page, when the id, version or page
// changes while one is still in flight.
let loads = 0
let versionLoads = 0

async function load() {
  const mine = ++loads
  state.value = 'loading'
  restoreError.value = null
  void loadVersions()
  try {
    const d = props.version === undefined ? await api.getDeck(props.id) : await api.getVersion(props.id, props.version)
    if (mine !== loads) return
    deck.value = d
    state.value = 'ready'
  } catch (err) {
    if (mine !== loads) return
    deck.value = null
    state.value = err instanceof ApiError && err.status === 404 ? 'notFound' : 'failed'
  }
}

async function loadVersions() {
  const mine = ++versionLoads
  versionsState.value = 'loading'
  try {
    const list = await api.listVersions(props.id)
    if (mine !== versionLoads) return
    versions.value = list
    versionsState.value = 'ready'
  } catch {
    if (mine !== versionLoads) return
    versions.value = []
    versionsState.value = 'failed'
  }
}

// Another page or version of the deck is another visit too.
watch([() => props.id, () => props.version, () => props.page], load, { immediate: true })

async function restore() {
  const d = deck.value
  if (!d || restoringHere.value) return
  const mine = loads
  const job = `${d.id}@${d.version}`
  restoring.add(job)
  restoreError.value = null
  try {
    await api.rollback(d.id, d.version)
    // Opening the deck loads its versions again; a page the viewer moved to
    // meanwhile gets them again here, with the new latest one.
    if (mine === loads) await router.push(`/decks/${encodeURIComponent(d.id)}`)
    else if (props.id === d.id) void loadVersions()
  } catch (err) {
    if (mine !== loads) return
    restoreError.value = shareErrorKey(err)
    if (err instanceof ApiError && err.code === 'invalid_version') void loadVersions()
  } finally {
    restoring.delete(job)
  }
}

// The page of the route; one below 1 or not a number is no page.
const page = computed(() => {
  const n = Number(props.page)
  return props.page && Number.isSafeInteger(n) && n >= 1 ? n : undefined
})

// frameSrc is the frame URL at the page: Slidev's route to the slide, /<n>,
// as the path (a deck built with the default routerMode, history) and as the
// hash (routerMode hash, which reads only the hash); the query (the grant)
// stays.
const frameSrc = computed(() => {
  if (!deck.value) return ''
  const n = page.value
  if (n === undefined) return deck.value.frameUrl
  const url = new URL(deck.value.frameUrl)
  url.pathname = `/${n}`
  url.hash = `/${n}`
  return url.toString()
})

// Each load that shows the deck is one view.
useViewRecording(() => (state.value === 'ready' && deck.value ? deck.value.viewKey : undefined))

function deleted() {
  void router.replace('/')
}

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
        <template v-if="old" #notice>
          <div class="old-version">
            <p class="old-text">{{ t('deck.version.old', { n: deck.version }) }}</p>
            <div class="old-actions">
              <RouterLink :to="`/decks/${encodeURIComponent(deck.id)}`" class="latest-link">
                {{ t('deck.version.openLatest') }}
              </RouterLink>
              <ConfirmButton
                v-if="deck.owner"
                class="restore"
                :label="t('deck.version.restoreLabel', { n: deck.version })"
                :action="t('deck.version.restore')"
                :confirm-text="t('deck.version.restoreConfirm')"
                confirm-variant="primary"
                :pending="restoringHere"
                @confirm="restore"
              />
            </div>
            <p v-if="restoringHere" class="restoring" role="status">{{ t('deck.version.restoring', { n: deck.version }) }}</p>
            <FormError v-if="restoreError">{{ t(restoreError) }}</FormError>
          </div>
        </template>
        <template #heading>
          <AppHeading :level="1" size="2xl" class="title">{{ deck.title }}</AppHeading>
        </template>
        <template v-if="deck.owner" #actions>
          <ShareControl
            :deck-id="deck.id"
            :visibility="deck.visibility"
            :version="deck.version"
            :latest-version="deck.latestVersion"
            @update:visibility="visibilitySaved"
          />
          <DeckDeleteControl :deck-id="deck.id" :title="deck.title" @deleted="deleted" />
        </template>
        <template #below>
          <TagList :tags="deck.tags" :plain="!currentUser" class="tags" />
          <VersionHistory
            v-if="versionsState === 'ready' && versions.length > 0"
            :deck-id="deck.id"
            :versions="versions"
            :current="deck.version"
            class="versions"
          />
          <p v-else-if="versionsState === 'loading'" class="versions versions-loading" role="status">
            {{ t('deck.versions.loading') }}
          </p>
          <div v-else-if="versionsState === 'failed'" class="versions versions-failed">
            <FormError>{{ t('deck.versions.failed') }}</FormError>
            <AppButton variant="secondary" class="retry-versions" @click="loadVersions">{{ t('deck.retry') }}</AppButton>
          </div>
          <DeckStats v-if="deck.owner" :deck-id="deck.id" :versions="versions" class="stats" />
        </template>
      </DeckFrame>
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
.old-version {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-3) var(--space-4);
  padding: var(--space-3) var(--space-4);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  background: var(--color-surface-raised);
}
.old-text {
  flex: 1 1 16rem;
  min-width: 0;
  font-weight: var(--weight-medium);
  line-height: 1.5;
  overflow-wrap: anywhere;
}
.old-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2) var(--space-4);
}
.latest-link {
  display: inline-flex;
  align-items: center;
  min-height: var(--touch-min);
  color: var(--color-accent);
  font-weight: var(--weight-medium);
  text-underline-offset: 0.2em;
}
.restoring,
.old-version :deep(.form-error) {
  flex-basis: 100%;
}
.restoring {
  color: var(--color-text-muted);
}
.versions,
.stats {
  margin-top: var(--space-7);
}
.versions-loading {
  color: var(--color-text-subtle);
}
.versions-failed {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-4);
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
