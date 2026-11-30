<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import type { CreatedApiToken } from '../../api/client'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import CodeSnippet from '../atoms/CodeSnippet.vue'
import FormError from '../atoms/FormError.vue'
import TextField from '../molecules/TextField.vue'

// The form that creates a personal API token by name. The page creates it,
// calls reset() and passes the answer as created: the token is shown once,
// in a callout above the form, until it is dismissed.
const props = withDefaults(
  defineProps<{ error?: string | null; pending?: boolean; created?: CreatedApiToken | null }>(),
  { error: null, pending: false, created: null },
)
const emit = defineEmits<{ submit: [name: string]; dismiss: [] }>()
const { t } = useI18n()

const name = ref('')
const calloutTitle = ref<HTMLElement | null>(null)

function submit() {
  if (props.pending) return
  emit('submit', name.value)
}

function reset() {
  name.value = ''
}

// Focus follows the new token, so a screen reader reads it out and the
// copy button is one Tab away; after Done it goes back to the name field.
watch(
  () => props.created,
  async (now) => {
    if (!now) return
    await nextTick()
    calloutTitle.value?.focus()
  },
)

function dismiss() {
  emit('dismiss')
  document.getElementById('new-token-name')?.focus()
}

defineExpose({ reset })
</script>

<template>
  <div class="token-create-form">
    <Transition name="callout">
      <section v-if="created" :key="created.id" class="callout" aria-labelledby="new-token-title">
        <h3 id="new-token-title" ref="calloutTitle" class="callout-title" tabindex="-1">
          {{ t('settings.tokens.newTitle', { name: created.name }) }}
        </h3>
        <p class="callout-hint">{{ t('settings.tokens.newHint') }}</p>
        <CodeSnippet :code="created.token" :prompt="false" :copy-label="t('settings.tokens.copyToken')" />
        <AppButton variant="secondary" class="dismiss" @click="dismiss">
          {{ t('settings.tokens.dismiss') }}
        </AppButton>
      </section>
    </Transition>
    <form class="form" novalidate @submit.prevent="submit">
      <Transition name="error">
        <FormError v-if="error">{{ error }}</FormError>
      </Transition>
      <div class="field">
        <TextField
          id="new-token-name"
          v-model="name"
          :label="t('settings.tokens.name')"
          name="name"
          type="text"
          autocomplete="off"
          aria-describedby="new-token-name-hint"
        />
        <p id="new-token-name-hint" class="hint">{{ t('settings.tokens.nameHint') }}</p>
      </div>
      <AppButton class="submit" type="submit" :disabled="pending">
        {{ pending ? t('settings.tokens.submitting') : t('settings.tokens.submit') }}
      </AppButton>
    </form>
  </div>
</template>

<style scoped>
.token-create-form,
.form {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}
.field {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.hint {
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  line-height: 1.5;
}
.submit {
  width: 100%;
}
/* The one place on the page that holds something to act on now: an accent
   edge and tint, not a second colour. */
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
  color: var(--color-text);
  font-size: var(--text-lg);
  font-weight: var(--weight-bold);
  line-height: 1.35;
  overflow-wrap: anywhere;
}
.callout-title:focus {
  outline: none;
}
.callout-hint {
  color: var(--color-text-muted);
  line-height: 1.5;
}
/* A token is one 47-character word: it gets its own rows, with the copy
   button under it, at any width. */
.callout :deep(.code-snippet) {
  flex-direction: column;
  align-items: stretch;
  gap: var(--space-2);
  padding: var(--space-3);
  border-radius: var(--radius-md);
}
.callout :deep(.code) {
  padding: var(--space-1) var(--space-2);
  font-size: var(--text-md);
  line-height: 1.5;
  text-align: left;
  white-space: normal;
  /* Not at a hyphen only: the line ends where the box does, so a "-" at
     the end of a row is part of the token, never a soft break. */
  word-break: break-all;
}
.dismiss {
  align-self: flex-end;
}
.callout-enter-active,
.callout-leave-active,
.error-enter-active {
  transition:
    opacity var(--duration-base) var(--ease-out),
    transform var(--duration-base) var(--ease-out);
}
.callout-enter-from,
.callout-leave-to,
.error-enter-from {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
