<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import FormError from '../atoms/FormError.vue'
import TextField from '../molecules/TextField.vue'

// The form that adds a group by name. The page creates it and calls
// reset() when that worked.
const props = withDefaults(defineProps<{ error?: string | null; pending?: boolean }>(), {
  error: null,
  pending: false,
})
const emit = defineEmits<{ submit: [name: string] }>()
const { t } = useI18n()

const name = ref('')

function submit() {
  if (props.pending) return
  emit('submit', name.value)
}

function reset() {
  name.value = ''
}

defineExpose({ reset })
</script>

<template>
  <form class="group-create-form" novalidate @submit.prevent="submit">
    <Transition name="error">
      <FormError v-if="error">{{ error }}</FormError>
    </Transition>
    <TextField
      id="new-group-name"
      v-model="name"
      :label="t('admin.groups.name')"
      name="name"
      type="text"
      autocomplete="off"
    />
    <AppButton class="submit" type="submit" :disabled="pending">
      {{ pending ? t('admin.groups.submitting') : t('admin.groups.submit') }}
    </AppButton>
  </form>
</template>

<style scoped>
.group-create-form {
  display: flex;
  flex-direction: column;
  gap: var(--space-5);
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
