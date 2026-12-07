<script setup lang="ts">
import { nextTick, ref, useId } from 'vue'
import { api, ApiError } from '../../api/client'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import AppHeading from '../atoms/AppHeading.vue'
import FormError from '../atoms/FormError.vue'

// The owner's Delete deck button and the dialog that asks first. The dialog
// names the deck and says what goes with it; focus starts on Cancel, so
// Enter never deletes by accident, and only the confirm button is red. A
// deck already gone (404) counts as deleted. While the request is in flight
// nothing closes the dialog, so its outcome is always seen.
const props = defineProps<{ deckId: string; title: string }>()
const emit = defineEmits<{ deleted: [] }>()
const { t } = useI18n()
const id = useId()

const dialog = ref<HTMLDialogElement>()
const opener = ref<InstanceType<typeof AppButton>>()
const cancelButton = ref<InstanceType<typeof AppButton>>()
const confirmButton = ref<InstanceType<typeof AppButton>>()
const isOpen = ref(false)
const pending = ref(false)
const failed = ref(false)

function open() {
  if (pending.value) return
  failed.value = false
  isOpen.value = true
  const d = dialog.value
  // jsdom has no showModal: the open attribute shows it there.
  if (typeof d?.showModal === 'function') d.showModal()
  else d?.setAttribute('open', '')
  ;(cancelButton.value?.$el as HTMLElement | undefined)?.focus()
}

function close() {
  const d = dialog.value
  if (typeof d?.close === 'function') d.close()
  else {
    d?.removeAttribute('open')
    closed()
  }
}

function cancel() {
  if (!pending.value) close()
}

// After Cancel, Esc or a click on the backdrop, focus goes back to the
// opener.
function closed() {
  if (!isOpen.value) return
  isOpen.value = false
  ;(opener.value?.$el as HTMLElement | undefined)?.focus()
}

// Esc while deleting keeps the dialog open.
function escaped(e: Event) {
  if (pending.value) e.preventDefault()
}

// Only a press that starts and ends on the backdrop closes the dialog.
let pressedBackdrop = false

function pressed(e: PointerEvent) {
  pressedBackdrop = e.target === dialog.value
}

function released(e: PointerEvent) {
  if (e.target !== dialog.value) pressedBackdrop = false
}

function backdrop(e: MouseEvent) {
  if (pressedBackdrop && e.target === dialog.value) cancel()
  pressedBackdrop = false
}

async function remove() {
  if (pending.value) return
  pending.value = true
  failed.value = false
  let gone = false
  try {
    await api.deleteDeck(props.deckId)
    gone = true
  } catch (err) {
    // Already gone, by another tab or client: what was asked is done.
    gone = err instanceof ApiError && err.status === 404
    failed.value = !gone
  } finally {
    pending.value = false
  }
  if (!gone) {
    // The confirm button lost focus while it was disabled: give it back, so
    // the keyboard can try again from where it was.
    await nextTick()
    ;(confirmButton.value?.$el as HTMLElement | undefined)?.focus()
    return
  }
  close()
  emit('deleted')
}
</script>

<template>
  <div class="deck-delete-control">
    <AppButton
      ref="opener"
      variant="secondary"
      class="delete-open"
      aria-haspopup="dialog"
      :aria-expanded="isOpen"
      :disabled="pending"
      @click="open"
    >
      <svg class="icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <path d="M3.5 5.5h13M8 5.5V4h4v1.5M5.5 5.5l.75 11h7.5l.75-11M8.5 8.5v5M11.5 8.5v5" />
      </svg>
      {{ t('deck.delete.open') }}
    </AppButton>
    <dialog
      ref="dialog"
      class="dialog"
      :aria-labelledby="`${id}-title`"
      :aria-describedby="`${id}-warning`"
      @cancel="escaped"
      @close="closed"
      @pointerdown="pressed"
      @pointerup="released"
      @click="backdrop"
    >
      <div class="panel">
        <AppHeading :id="`${id}-title`" size="lg" class="title">
          {{ t('deck.delete.title', { title }) }}
        </AppHeading>
        <p :id="`${id}-warning`" class="warning">{{ t('deck.delete.warning') }}</p>
        <FormError v-if="failed">{{ t('deck.delete.failed') }}</FormError>
        <div class="actions">
          <AppButton ref="cancelButton" variant="secondary" class="delete-cancel" :disabled="pending" @click="cancel">
            {{ t('deck.delete.cancel') }}
          </AppButton>
          <AppButton
            ref="confirmButton"
            variant="danger"
            class="delete-confirm"
            :disabled="pending"
            :aria-busy="pending"
            @click="remove"
          >
            {{ pending ? t('deck.delete.pending') : t('deck.delete.confirm') }}
          </AppButton>
        </div>
      </div>
    </dialog>
  </div>
</template>

<style scoped>
.deck-delete-control {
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
  width: min(30rem, calc(100vw - 2 * var(--space-4)));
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
  animation: rise var(--duration-fast) var(--ease-out);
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
  gap: var(--space-4);
  padding: var(--space-6);
}
/* A long title, in English or Japanese, wraps instead of being cut. */
.title {
  overflow-wrap: anywhere;
}
.warning {
  color: var(--color-text-muted);
  line-height: var(--leading-normal);
}
.actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: var(--space-3);
  margin-top: var(--space-2);
}
@media (max-width: 40rem) {
  .panel {
    padding: var(--space-5) var(--space-4) var(--space-4);
  }
  .actions > * {
    flex: 1 1 auto;
  }
}
</style>
