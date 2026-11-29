<script setup lang="ts">
import { ref } from 'vue'
import type { Role } from '../../api/client'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import AppCheckbox from '../atoms/AppCheckbox.vue'
import FormError from '../atoms/FormError.vue'
import TextField from '../molecules/TextField.vue'

// The form that adds a user: a username, an initial password, and whether
// the user is an admin (a user unless checked). The page creates the user
// and calls reset() when that worked.
const props = withDefaults(defineProps<{ error?: string | null; pending?: boolean }>(), {
  error: null,
  pending: false,
})
const emit = defineEmits<{ submit: [username: string, password: string, role: Role] }>()
const { t } = useI18n()

const username = ref('')
const password = ref('')
const admin = ref(false)

function submit() {
  if (props.pending) return
  emit('submit', username.value, password.value, admin.value ? 'admin' : 'user')
}

function reset() {
  username.value = ''
  password.value = ''
  admin.value = false
}

defineExpose({ reset })
</script>

<template>
  <form class="user-create-form" novalidate @submit.prevent="submit">
    <Transition name="error">
      <FormError v-if="error">{{ error }}</FormError>
    </Transition>
    <div class="field">
      <TextField
        id="new-user-username"
        v-model="username"
        :label="t('admin.users.username')"
        name="username"
        type="text"
        autocomplete="off"
        autocapitalize="none"
        spellcheck="false"
        aria-describedby="new-user-username-hint"
      />
      <p id="new-user-username-hint" class="hint">{{ t('admin.users.usernameHint') }}</p>
    </div>
    <div class="field">
      <TextField
        id="new-user-password"
        v-model="password"
        :label="t('admin.users.password')"
        name="password"
        type="password"
        autocomplete="new-password"
        aria-describedby="new-user-password-hint"
      />
      <p id="new-user-password-hint" class="hint">{{ t('admin.users.passwordHint') }}</p>
    </div>
    <AppCheckbox id="new-user-admin" v-model="admin" :label="t('admin.users.makeAdmin')" />
    <AppButton class="submit" type="submit" :disabled="pending">
      {{ pending ? t('admin.users.submitting') : t('admin.users.submit') }}
    </AppButton>
  </form>
</template>

<style scoped>
.user-create-form {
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
