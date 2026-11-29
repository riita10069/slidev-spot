<script setup lang="ts">
import AppInput from '../atoms/AppInput.vue'

// A label over a large input. Native input attributes (type, autocomplete,
// ...) go to the input, not the wrapper.
defineOptions({ inheritAttrs: false })
defineProps<{ id: string; label: string }>()
const model = defineModel<string>({ default: '' })
</script>

<template>
  <div class="text-field">
    <label class="label" :for="id">{{ label }}</label>
    <AppInput :id="id" v-model="model" v-bind="$attrs" />
  </div>
</template>

<style scoped>
.text-field {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.label {
  color: var(--color-text);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
}
</style>
