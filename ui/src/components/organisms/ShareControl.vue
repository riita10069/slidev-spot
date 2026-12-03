<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import {
  api,
  ApiError,
  shareErrorKey,
  type CreatedShareLink,
  type DeckGroup,
  type ShareLink,
  type Visibility,
  type VisibilityLevel,
} from '../../api/client'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import AppInput from '../atoms/AppInput.vue'
import AppSelect from '../atoms/AppSelect.vue'
import FormError from '../atoms/FormError.vue'
import StatusMessage from '../atoms/StatusMessage.vue'
import ShareLinkList from './ShareLinkList.vue'
import VisibilityPicker from './VisibilityPicker.vue'

// The owner's Share button and the dialog it opens: who may see the deck,
// and its share links. Opening asks for the owner's groups and the live
// links afresh. A new link's URL is shown once, in a read-only field with
// Copy, until the dialog closes. A new link shows the version showing on
// the page (version) or always the deck's latest one (latestVersion is the
// newest number now); it starts on the version showing, so from the deck
// page the path to a copied link is still Share, Create link, Copy.
const props = defineProps<{ deckId: string; visibility?: Visibility; version: number; latestVersion?: number }>()
const emit = defineEmits<{ 'update:visibility': [visibility: Visibility] }>()
const { t } = useI18n()
const id = useId()

const dialog = ref<HTMLDialogElement>()
const opener = ref<InstanceType<typeof AppButton>>()
const urlField = ref<InstanceType<typeof AppInput>>()
const copyButton = ref<InstanceType<typeof AppButton>>()
const isOpen = ref(false)

const visibility = ref<Visibility>(props.visibility ?? { level: 'private', groups: [] })
watch(
  () => props.visibility,
  (v) => {
    if (v) visibility.value = v
  },
)
const groups = ref<DeckGroup[] | null>(null)
const groupsFailed = ref(false)
const saving = ref(false)
const saveError = ref<string | null>(null)
const saved = ref(false)

const expiryOptions = [
  { value: '3600', label: t('share.expiry.hour') },
  { value: '86400', label: t('share.expiry.day') },
  { value: '604800', label: t('share.expiry.week') },
  { value: '2592000', label: t('share.expiry.month') },
  { value: '7776000', label: t('share.expiry.quarter') },
]
const expiry = ref('604800')
const pin = ref<'version' | 'latest'>('version')
const pinOptions = computed(() => [
  { value: 'version', label: t('share.links.pin.version', { n: props.version }) },
  {
    value: 'latest',
    label:
      props.latestVersion !== undefined && props.latestVersion !== props.version
        ? t('share.links.pin.latestNow', { n: props.latestVersion })
        : t('share.links.pin.latest'),
  },
])
const links = ref<ShareLink[]>([])
const linksState = ref<'loading' | 'ready' | 'failed'>('loading')
const creating = ref(false)
const created = ref<CreatedShareLink | null>(null)
const copyState = ref<'idle' | 'copied' | 'manual'>('idle')
const linkError = ref<string | null>(null)
const revoking = ref<number[]>([])
const revoked = ref(false)

// Only the newest load may change the dialog, when it is closed and opened
// again while one is still in flight. The links made or revoked here since
// a list was asked for are applied to it when it comes.
let loads = 0
let linkEdits: ({ add: ShareLink } | { remove: number })[] = []

function edited(list: ShareLink[], edits: typeof linkEdits): ShareLink[] {
  for (const e of edits) {
    list = 'add' in e ? [e.add, ...list.filter((l) => l.id !== e.add.id)] : list.filter((l) => l.id !== e.remove)
  }
  return list
}

async function loadLinks() {
  const mine = loads
  const from = linkEdits.length
  linksState.value = 'loading'
  try {
    const got = await api.listLinks(props.deckId)
    if (mine !== loads) return
    links.value = edited(got, linkEdits.slice(from))
    linksState.value = 'ready'
  } catch {
    if (mine === loads) linksState.value = 'failed'
  }
}

async function loadGroups() {
  const mine = loads
  groups.value = null
  groupsFailed.value = false
  try {
    const got = await api.myGroups()
    if (mine === loads) groups.value = got
  } catch {
    if (mine === loads) groupsFailed.value = true
  }
}

function open() {
  loads++
  linkEdits = []
  saveError.value = null
  saved.value = false
  linkError.value = null
  revoked.value = false
  created.value = null
  copyState.value = 'idle'
  isOpen.value = true
  const d = dialog.value
  // jsdom has no showModal: the open attribute shows it there.
  if (typeof d?.showModal === 'function') d.showModal()
  else d?.setAttribute('open', '')
  void loadLinks()
  void loadGroups()
}

function close() {
  const d = dialog.value
  if (typeof d?.close === 'function') d.close()
  else {
    d?.removeAttribute('open')
    closed()
  }
}

// After Close, Esc or a click on the backdrop: the URL of a new link is not
// shown again, and focus goes back to Share.
function closed() {
  if (!isOpen.value) return
  isOpen.value = false
  created.value = null
  ;(opener.value?.$el as HTMLElement | undefined)?.focus()
}

// Only a press that starts and ends on the backdrop closes the dialog: one
// that starts or ends in the panel (selecting the URL, say) clicks the
// dialog too, as the common ancestor.
let pressedBackdrop = false

function pressed(e: PointerEvent) {
  pressedBackdrop = e.target === dialog.value
}

function released(e: PointerEvent) {
  if (e.target !== dialog.value) pressedBackdrop = false
}

function backdrop(e: MouseEvent) {
  if (pressedBackdrop && e.target === dialog.value) close()
  pressedBackdrop = false
}

async function save(level: VisibilityLevel, ids: number[]) {
  saving.value = true
  saveError.value = null
  saved.value = false
  try {
    visibility.value = await api.setVisibility(props.deckId, level, ids)
    saved.value = true
    emit('update:visibility', visibility.value)
  } catch (err) {
    saveError.value = t(shareErrorKey(err))
  } finally {
    saving.value = false
  }
}

async function create() {
  if (creating.value) return
  const opening = loads
  const version = pin.value === 'latest' ? 'latest' : props.version
  creating.value = true
  linkError.value = null
  revoked.value = false
  copyState.value = 'idle'
  try {
    const link = await api.createLink(props.deckId, Number(expiry.value), version)
    // Closed (and maybe opened again) meanwhile: the URL is not shown, but
    // the list still gets the link.
    if (opening === loads && isOpen.value) created.value = link
    const listed = { id: link.id, version: link.version, createdAt: link.createdAt, expiresAt: link.expiresAt }
    linkEdits.push({ add: listed })
    links.value = edited(links.value, [{ add: listed }])
    // A load in flight applies the new link when it comes; after a failed
    // one, the list is asked for again, the new link in it.
    if (linksState.value === 'failed') void loadLinks()
    if (opening !== loads || !isOpen.value) return
    await nextTick()
    ;(copyButton.value?.$el as HTMLElement | undefined)?.focus()
  } catch (err) {
    if (opening === loads && isOpen.value) linkError.value = t(shareErrorKey(err))
  } finally {
    creating.value = false
  }
}

async function copy() {
  const url = created.value?.url
  if (!url) return
  try {
    await navigator.clipboard.writeText(url)
    copyState.value = 'copied'
    return
  } catch {
    // No async clipboard (a plain-http origin or a denied permission):
    // select the field so the copy shortcut works, and try the legacy copy.
  }
  const field = urlField.value?.$el as HTMLInputElement | undefined
  field?.focus()
  field?.select()
  let ok = false
  try {
    ok = document.execCommand?.('copy') ?? false
  } catch {
    ok = false
  }
  copyState.value = ok ? 'copied' : 'manual'
}

async function revoke(link: ShareLink) {
  const opening = loads
  revoking.value = [...revoking.value, link.id]
  linkError.value = null
  revoked.value = false
  try {
    await api.revokeLink(props.deckId, link.id)
    linkEdits.push({ remove: link.id })
    links.value = edited(links.value, [{ remove: link.id }])
    if (created.value?.id === link.id) created.value = null
    if (opening === loads && isOpen.value) revoked.value = true
  } catch (err) {
    if (opening !== loads || !isOpen.value) return
    linkError.value = t(shareErrorKey(err))
    // Already gone: show the links as they are now.
    if (err instanceof ApiError && err.status === 404) void loadLinks()
  } finally {
    revoking.value = revoking.value.filter((x) => x !== link.id)
  }
}
</script>

<template>
  <div class="share-control">
    <AppButton
      ref="opener"
      variant="secondary"
      class="share-open"
      aria-haspopup="dialog"
      :aria-expanded="isOpen"
      @click="open"
    >
      <svg class="icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <path d="M10 12.5V3M6.5 6.5 10 3l3.5 3.5M5 9.5H4.5v7h11v-7H15" />
      </svg>
      {{ t('share.open') }}
    </AppButton>
    <dialog
      ref="dialog"
      class="dialog"
      :aria-labelledby="`${id}-title`"
      @close="closed"
      @pointerdown="pressed"
      @pointerup="released"
      @click="backdrop"
    >
      <div v-if="isOpen" class="panel">
        <header class="head">
          <h2 :id="`${id}-title`" class="title">{{ t('share.title') }}</h2>
          <AppButton variant="secondary" class="close" :aria-label="t('share.close')" @click="close">
            <svg class="icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
              <path d="M5 5l10 10M15 5 5 15" />
            </svg>
          </AppButton>
        </header>

        <section class="section">
          <VisibilityPicker
            :visibility="visibility"
            :groups="groups"
            :groups-failed="groupsFailed"
            :pending="saving"
            :error="saveError"
            :saved="saved"
            @save="save"
          />
        </section>

        <section class="section" :aria-labelledby="`${id}-links`">
          <h3 :id="`${id}-links`" class="section-title">{{ t('share.links.title') }}</h3>
          <p class="lead">{{ t('share.links.lead') }}</p>
          <form class="create" novalidate @submit.prevent="create">
            <div class="field pin">
              <label :for="`${id}-pin`" class="label">{{ t('share.links.pin') }}</label>
              <AppSelect
                :id="`${id}-pin`"
                :model-value="pin"
                :options="pinOptions"
                @update:model-value="pin = $event === 'latest' ? 'latest' : 'version'"
              />
            </div>
            <div class="field expiry">
              <label :for="`${id}-expiry`" class="label">{{ t('share.links.expiry') }}</label>
              <AppSelect :id="`${id}-expiry`" v-model="expiry" :options="expiryOptions" />
            </div>
            <AppButton class="create-link" type="submit" :disabled="creating">
              {{ creating ? t('share.links.creating') : t('share.links.create') }}
            </AppButton>
          </form>
          <FormError v-if="linkError">{{ linkError }}</FormError>
          <StatusMessage v-else-if="revoked">{{ t('share.links.revoked') }}</StatusMessage>
          <Transition name="reveal">
            <div v-if="created" :key="created.id" class="callout">
              <p class="callout-title">{{ t('share.links.newTitle') }}</p>
              <p class="callout-hint">{{ t('share.links.newHint') }}</p>
              <div class="url-row">
                <AppInput
                  ref="urlField"
                  class="url"
                  :model-value="created.url"
                  readonly
                  :aria-label="t('share.links.url')"
                  @focus="($event.target as HTMLInputElement).select()"
                />
                <AppButton ref="copyButton" class="copy" :aria-label="t('share.links.copy')" @click="copy">
                  {{ t('code.copy') }}
                </AppButton>
              </div>
              <StatusMessage v-if="copyState === 'copied'">{{ t('share.links.copied') }}</StatusMessage>
              <p v-else-if="copyState === 'manual'" class="callout-hint" role="status">
                {{ t('share.links.copyManual') }}
              </p>
            </div>
          </Transition>
          <h4 class="list-title">{{ t('share.links.active') }}</h4>
          <p v-if="linksState === 'loading'" class="note" role="status">{{ t('share.links.loading') }}</p>
          <div v-else-if="linksState === 'failed'" class="failed">
            <FormError>{{ t('share.links.failed') }}</FormError>
            <AppButton variant="secondary" class="retry" @click="loadLinks">{{ t('share.links.retry') }}</AppButton>
          </div>
          <ShareLinkList v-else :links="links" :pending-ids="revoking" @revoke="revoke" />
        </section>
      </div>
    </dialog>
  </div>
</template>

<style scoped>
.share-control {
  display: contents;
}
.icon {
  width: 1.25rem;
  height: 1.25rem;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.75;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.dialog {
  width: min(40rem, calc(100vw - 2 * var(--space-4)));
  max-height: calc(100dvh - 2 * var(--space-4));
  margin: auto;
  padding: 0;
  overflow: auto;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-lg);
  background: var(--color-surface);
  color: var(--color-text);
  box-shadow: var(--shadow-raised);
}
.dialog[open] {
  animation: rise var(--duration-base) var(--ease-out);
}
.dialog::backdrop {
  background: rgb(0 0 0 / 0.45);
}
@keyframes rise {
  from {
    opacity: 0;
    transform: translateY(8px) scale(0.98);
  }
}
.panel {
  display: flex;
  flex-direction: column;
  gap: var(--space-6);
  padding: var(--space-5) var(--space-6) var(--space-6);
}
.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-4);
}
.title {
  font-size: var(--text-xl);
  font-weight: var(--weight-bold);
  line-height: var(--leading-tight);
}
.close {
  flex: none;
  padding: 0;
  width: var(--control-height);
}
.section {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}
.section + .section {
  padding-top: var(--space-6);
  border-top: 1px solid var(--color-border);
}
.section-title {
  font-size: var(--text-lg);
  font-weight: var(--weight-bold);
  line-height: 1.35;
}
.lead,
.note {
  color: var(--color-text-muted);
  line-height: 1.5;
}
.create {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: var(--space-3);
}
/* The version choice gets the wider half, so its longest option is not cut;
   Create link takes a row of its own below the two choices. */
.field {
  display: flex;
  flex: 1 1 12rem;
  flex-direction: column;
  gap: var(--space-2);
}
.pin {
  flex-grow: 2;
}
.label {
  font-weight: var(--weight-medium);
}
.create-link {
  flex: 1 1 100%;
}
/* The one thing to act on now: an accent edge and tint, not a second colour. */
.callout {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-4) var(--space-5);
  border: 1px solid color-mix(in srgb, var(--color-accent) 45%, var(--color-border));
  border-radius: var(--radius-lg);
  background: color-mix(in srgb, var(--color-accent) 7%, var(--color-surface));
}
.callout-title {
  font-weight: var(--weight-bold);
  line-height: 1.35;
}
.callout-hint {
  color: var(--color-text-muted);
  line-height: 1.5;
}
.url-row {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
}
.url {
  flex: 1 1 14rem;
  min-width: 0;
  font-family: var(--font-mono);
  font-size: var(--text-sm);
}
.copy {
  flex: 1 0 auto;
}
.list-title {
  margin: 0;
  font-size: var(--text-md);
  font-weight: var(--weight-bold);
}
.failed {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-3);
}
@media (max-width: 40rem) {
  .panel {
    padding: var(--space-4);
  }
}
.reveal-enter-active,
.reveal-leave-active {
  transition:
    opacity var(--duration-base) var(--ease-out),
    transform var(--duration-base) var(--ease-out);
}
.reveal-enter-from,
.reveal-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
