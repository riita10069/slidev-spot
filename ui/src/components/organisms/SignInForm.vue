<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import FormError from '../atoms/FormError.vue'
import TextField from '../molecules/TextField.vue'

// The username and password form. It only collects the two values; the page
// signs in and passes back the one message to show when that fails. When
// SSO is the first choice above it, its submit steps back to secondary.
const props = withDefaults(
  defineProps<{ error?: string | null; pending?: boolean; submitVariant?: 'primary' | 'secondary' }>(),
  { error: null, pending: false, submitVariant: 'primary' },
)
const emit = defineEmits<{ submit: [username: string, password: string] }>()
const { t } = useI18n()

const username = ref('')
const password = ref('')

function submit() {
  if (props.pending) return
  emit('submit', username.value, password.value)
}
</script>

<template>
  <form class="sign-in-form" novalidate @submit.prevent="submit">
    <Transition name="error">
      <FormError v-if="error">{{ error }}</FormError>
    </Transition>
    <TextField
      id="signin-username"
      v-model="username"
      :label="t('signin.username')"
      name="username"
      type="text"
      autocomplete="username"
      autocapitalize="none"
      spellcheck="false"
      :aria-invalid="error ? 'true' : undefined"
    />
    <TextField
      id="signin-password"
      v-model="password"
      :label="t('signin.password')"
      name="password"
      type="password"
      autocomplete="current-password"
      :aria-invalid="error ? 'true' : undefined"
    />
    <AppButton class="submit" type="submit" :variant="submitVariant" :disabled="pending">
      {{ pending ? t('signin.submitting') : t('signin.submit') }}
    </AppButton>
  </form>
</template>

<style scoped>
.sign-in-form {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
}
.submit {
  width: 100%;
  min-height: 3.25rem;
  margin-top: var(--space-2);
}
.error-enter-active {
  transition:
    opacity var(--duration-base) var(--ease-out),
    transform var(--duration-base) var(--ease-out);
}
.error-enter-from {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
