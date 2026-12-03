<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'

// A removal in two steps: the first press asks, the second (red) one
// removes. label names what goes, for screen readers ("Remove aiko");
// describedby points at a reason when the button is disabled. action and
// confirmText replace the words on the two buttons ("Remove", "Remove for
// good"), for a removal with another name, such as revoking a token. Esc
// while asking cancels the confirm step only: its default is prevented, so
// a dialog around the button stays open. confirmVariant is the second
// button's look: red for a removal (the default), primary for a step that
// removes nothing, such as restoring a version.
const props = withDefaults(
  defineProps<{
    label: string
    disabled?: boolean
    pending?: boolean
    describedby?: string
    action?: string
    confirmText?: string
    confirmVariant?: 'danger' | 'primary'
  }>(),
  {
    disabled: false,
    pending: false,
    describedby: undefined,
    action: undefined,
    confirmText: undefined,
    confirmVariant: 'danger',
  },
)
const emit = defineEmits<{ confirm: [] }>()
const { t } = useI18n()

const asking = ref(false)
const root = ref<HTMLElement | null>(null)
// Set by this button's own confirm, so a pending state that another
// control started never moves focus here.
let confirmed = false

function ask() {
  if (props.disabled || props.pending) return
  asking.value = true
}

function cancel() {
  asking.value = false
}

// The swap is out-in, so the new button exists only once it has entered;
// focus follows it there, so the keyboard keeps its place. The first
// render does not enter, so nothing takes focus on load.
function entered(el: Element) {
  const target = el.matches('button') ? el : el.querySelector('.confirm')
  ;(target as HTMLElement | null)?.focus()
}

function confirm() {
  if (props.disabled || props.pending) return
  asking.value = false
  confirmed = true
  emit('confirm')
}

// While the removal is pending the Remove button is disabled and cannot
// hold focus. If the request fails the row stays, so once it is enabled
// again, focus goes back to it unless the user has moved on. (When a
// reload has disabled it, the page moves focus instead.)
watch(
  () => props.pending,
  async (now, before) => {
    if (now || !before || !confirmed) return
    confirmed = false
    if (asking.value) return
    await nextTick()
    const active = document.activeElement
    if (active && active !== document.body) return
    root.value?.querySelector<HTMLElement>('.ask')?.focus()
  },
)
</script>

<template>
  <span ref="root" class="confirm-button" @keydown.esc="asking && ($event.preventDefault(), cancel())">
    <Transition name="swap" mode="out-in" @after-enter="entered">
      <span v-if="asking" key="asking" class="steps" role="group" :aria-label="label">
        <AppButton variant="secondary" class="cancel" @click="cancel">{{ t('admin.cancel') }}</AppButton>
        <AppButton :variant="confirmVariant" class="confirm" :disabled="disabled || pending" @click="confirm">
          {{ confirmText ?? t('admin.confirm') }}
        </AppButton>
      </span>
      <AppButton
        v-else
        key="ask"
        variant="secondary"
        class="ask"
        :aria-label="label"
        :aria-describedby="describedby"
        :disabled="disabled || pending"
        @click="ask"
      >
        {{ action ?? t('admin.remove') }}
      </AppButton>
    </Transition>
  </span>
</template>

<style scoped>
.confirm-button {
  display: inline-flex;
}
.steps {
  display: inline-flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: var(--space-2);
}
.swap-enter-active,
.swap-leave-active {
  transition:
    opacity var(--duration-fast) var(--ease-out),
    transform var(--duration-fast) var(--ease-out);
}
.swap-enter-from,
.swap-leave-to {
  opacity: 0;
  transform: scale(0.97);
}
</style>
