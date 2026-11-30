<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from '../../i18n'
import AppInput from '../atoms/AppInput.vue'

// The big search box over the deck list. Enter emits submit with the text
// (not while an IME is still composing, so Japanese input can be confirmed
// first), ArrowDown emits next (likewise) so the page can move focus to the first
// result, and the clear button empties the box, emits clear and keeps
// focus in it. focus() puts the caret in the box.
withDefaults(defineProps<{ id?: string }>(), { id: 'deck-search' })
const model = defineModel<string>({ default: '' })
const emit = defineEmits<{ submit: [query: string]; next: []; clear: [] }>()
const { t } = useI18n()

// Fewer than the server's 1024 bytes even for text that is all CJK.
const maxLength = 200

const input = ref<InstanceType<typeof AppInput> | null>(null)

function focus() {
  ;(input.value?.$el as HTMLInputElement | undefined)?.focus()
}

function onEnter(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  e.preventDefault()
  emit('submit', model.value)
}

// While an IME is composing, ArrowDown picks the next candidate.
function onDown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  e.preventDefault()
  emit('next')
}

function clear() {
  model.value = ''
  emit('clear')
  focus()
}

defineExpose({ focus })
</script>

<template>
  <div class="search-field" :class="{ 'has-clear': model }" role="search">
    <svg class="icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
      <circle cx="11" cy="11" r="6.5" />
      <path d="m16 16 4.5 4.5" />
    </svg>
    <AppInput
      :id="id"
      ref="input"
      v-model="model"
      class="input"
      type="search"
      :aria-label="t('search.label')"
      :placeholder="t('search.placeholder')"
      :maxlength="maxLength"
      autocomplete="off"
      enterkeyhint="search"
      spellcheck="false"
      @keydown.enter="onEnter"
      @keydown.down="onDown"
    />
    <button v-if="model" type="button" class="clear" :aria-label="t('search.clear')" @click="clear">
      <svg viewBox="0 0 24 24" aria-hidden="true" focusable="false">
        <path d="m7 7 10 10M17 7 7 17" />
      </svg>
    </button>
  </div>
</template>

<style scoped>
.search-field {
  position: relative;
  width: 100%;
}
.icon {
  position: absolute;
  top: 50%;
  left: var(--space-4);
  width: 1.5rem;
  height: 1.5rem;
  transform: translateY(-50%);
  fill: none;
  stroke: var(--color-text-subtle);
  stroke-width: 2;
  stroke-linecap: round;
  pointer-events: none;
}
.search-field .input {
  min-height: 3.75rem;
  padding-left: calc(var(--space-4) + 1.5rem + var(--space-3));
  padding-right: var(--space-4);
  border-radius: var(--radius-full);
  font-size: var(--text-lg);
  text-overflow: ellipsis;
  appearance: none;
}
/* Room for the clear button only while it shows, so the placeholder fits. */
.search-field.has-clear .input {
  padding-right: calc(var(--touch-min) + var(--space-3));
}
.search-field .input::placeholder {
  color: var(--color-text-subtle);
  opacity: 1;
}
/* The clear button below replaces the browser's own. */
.search-field .input::-webkit-search-cancel-button,
.search-field .input::-webkit-search-decoration {
  appearance: none;
}
.clear {
  position: absolute;
  top: 50%;
  right: var(--space-2);
  display: grid;
  place-items: center;
  width: var(--touch-min);
  height: var(--touch-min);
  padding: 0;
  border: 0;
  border-radius: var(--radius-full);
  background: transparent;
  color: var(--color-text-subtle);
  transform: translateY(-50%);
  cursor: pointer;
  transition:
    background-color var(--duration-fast) var(--ease-out),
    color var(--duration-fast) var(--ease-out);
}
.clear:hover {
  background: var(--color-surface-raised);
  color: var(--color-text);
}
.clear:focus-visible {
  outline: 3px solid var(--color-accent);
  outline-offset: 0;
}
@media (max-width: 40rem) {
  .icon {
    left: var(--space-3);
    width: 1.25rem;
    height: 1.25rem;
  }
  .search-field .input {
    padding-left: calc(var(--space-3) + 1.25rem + var(--space-2));
    font-size: var(--text-md);
  }
}
.clear svg {
  width: 1.25rem;
  height: 1.25rem;
  fill: none;
  stroke: currentColor;
  stroke-width: 2.25;
  stroke-linecap: round;
}
</style>
