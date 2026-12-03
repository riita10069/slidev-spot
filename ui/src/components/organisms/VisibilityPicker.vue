<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import type { DeckGroup, Visibility, VisibilityLevel } from '../../api/client'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import AppCheckbox from '../atoms/AppCheckbox.vue'
import FormError from '../atoms/FormError.vue'
import StatusMessage from '../atoms/StatusMessage.vue'

// Who besides the owner may see a deck: four large choices, the saved one
// marked "Now", and for groups a checkbox per group. groups are the
// owner's own groups (null while they load); a saved group the owner has
// since left is listed too, so it can be unticked. Save emits the choice;
// the parent saves it and passes the answer back as visibility, with saved
// set, which shows "Saved." until the choice changes again.
const props = withDefaults(
  defineProps<{
    visibility: Visibility
    groups: DeckGroup[] | null
    groupsFailed?: boolean
    pending?: boolean
    error?: string | null
    saved?: boolean
  }>(),
  { groupsFailed: false, pending: false, error: null, saved: false },
)
const emit = defineEmits<{ save: [level: VisibilityLevel, groups: number[]] }>()
const { t } = useI18n()
const id = useId()

const levels: VisibilityLevel[] = ['private', 'groups', 'signed_in', 'public']

const level = ref<VisibilityLevel>(props.visibility.level)
const chosen = ref<number[]>(props.visibility.groups.map((g) => g.id))

watch(
  () => props.visibility,
  (v) => {
    level.value = v.level
    chosen.value = v.groups.map((g) => g.id)
  },
)

const options = computed(() => {
  const mine = props.groups ?? []
  const left = props.visibility.groups.filter((g) => !mine.some((m) => m.id === g.id))
  return [...mine, ...left]
})

const sameIds = (a: number[], b: number[]) => a.length === b.length && [...a].sort().join() === [...b].sort().join()

const changed = computed(
  () =>
    level.value !== props.visibility.level ||
    (level.value === 'groups' && !sameIds(chosen.value, props.visibility.groups.map((g) => g.id))),
)

function toggle(groupId: number, on: boolean) {
  chosen.value = on ? [...chosen.value, groupId] : chosen.value.filter((x) => x !== groupId)
}

function save() {
  if (!changed.value || props.pending) return
  emit('save', level.value, level.value === 'groups' ? [...chosen.value] : [])
}
</script>

<template>
  <form class="visibility-picker" novalidate @submit.prevent="save">
    <fieldset class="levels">
      <legend class="legend">{{ t('share.visibility.title') }}</legend>
      <label v-for="l in levels" :key="l" class="level" :class="{ chosen: level === l }">
        <input v-model="level" class="radio" type="radio" :name="`${id}-level`" :value="l" />
        <span class="text">
          <span class="name">
            {{ t(`share.level.${l}`) }}
            <span v-if="l === visibility.level" class="current">{{ t('share.visibility.current') }}</span>
          </span>
          <span class="hint">{{ t(`share.level.${l}.hint`) }}</span>
        </span>
      </label>
    </fieldset>
    <Transition name="reveal">
      <fieldset v-if="level === 'groups'" class="groups">
        <legend class="legend sub">{{ t('share.groups.label') }}</legend>
        <FormError v-if="groupsFailed">{{ t('share.groups.failed') }}</FormError>
        <p v-if="!groupsFailed && groups === null && options.length === 0" class="note" role="status">
          {{ t('share.groups.loading') }}
        </p>
        <p v-else-if="groups !== null && options.length === 0" class="note">{{ t('share.groups.empty') }}</p>
        <div v-else-if="options.length > 0" class="group-list">
          <AppCheckbox
            v-for="g in options"
            :id="`${id}-group-${g.id}`"
            :key="g.id"
            :label="g.name"
            :model-value="chosen.includes(g.id)"
            @update:model-value="toggle(g.id, $event)"
          />
        </div>
      </fieldset>
    </Transition>
    <FormError v-if="error">{{ error }}</FormError>
    <StatusMessage v-else-if="saved && !changed">{{ t('share.visibility.saved') }}</StatusMessage>
    <AppButton class="save" type="submit" :disabled="!changed || pending">
      {{ pending ? t('share.visibility.saving') : t('share.visibility.save') }}
    </AppButton>
  </form>
</template>

<style scoped>
.visibility-picker {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}
.levels,
.groups {
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
.levels {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
  gap: var(--space-3);
}
.legend {
  grid-column: 1 / -1;
  margin-bottom: var(--space-3);
  padding: 0;
  color: var(--color-text);
  font-size: var(--text-lg);
  font-weight: var(--weight-bold);
  line-height: 1.35;
}
.legend.sub {
  margin-bottom: var(--space-1);
  font-size: var(--text-md);
}
.level {
  display: flex;
  align-items: flex-start;
  gap: var(--space-3);
  min-height: var(--touch-min);
  padding: var(--space-4);
  border: 1px solid var(--color-border-strong);
  border-radius: var(--radius-md);
  background: var(--color-surface);
  cursor: pointer;
  transition:
    background-color var(--duration-fast) var(--ease-out),
    border-color var(--duration-fast) var(--ease-out);
}
.level:hover {
  border-color: var(--color-text-subtle);
}
/* The one accent marks the choice: an edge and a faint tint. */
.level.chosen {
  border-color: var(--color-accent);
  background: color-mix(in srgb, var(--color-accent) 7%, var(--color-surface));
}
.radio {
  flex: none;
  appearance: none;
  display: inline-grid;
  place-items: center;
  width: 1.5rem;
  height: 1.5rem;
  margin: 0;
  border: 1.5px solid var(--color-border-strong);
  border-radius: var(--radius-full);
  background: var(--color-surface);
  cursor: pointer;
  transition: border-color var(--duration-fast) var(--ease-out);
}
.radio::after {
  content: '';
  width: 0.75rem;
  height: 0.75rem;
  border-radius: var(--radius-full);
  background: var(--color-accent);
  transform: scale(0);
  transition: transform var(--duration-fast) var(--ease-out);
}
.radio:checked {
  border-color: var(--color-accent);
}
.radio:checked::after {
  transform: scale(1);
}
.radio:focus-visible {
  outline: none;
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--color-accent) 22%, transparent);
}
.text {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  min-width: 0;
}
.name {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2);
  color: var(--color-text);
  font-weight: var(--weight-medium);
  line-height: 1.4;
}
.current {
  padding: 0 var(--space-2);
  border-radius: var(--radius-full);
  background: var(--color-surface-raised);
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  line-height: 1.6;
}
.hint {
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  line-height: 1.5;
}
.groups {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
}
.group-list {
  display: flex;
  flex-direction: column;
}
.group-list :deep(.label) {
  overflow-wrap: anywhere;
}
.note {
  color: var(--color-text-muted);
  line-height: 1.5;
}
.save {
  align-self: flex-start;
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
