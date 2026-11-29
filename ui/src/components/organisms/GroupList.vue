<script setup lang="ts">
import type { Group, User } from '../../api/client'
import { useI18n } from '../../i18n'
import GroupCard from './GroupCard.vue'

// Every group as a card; users is everyone who can be added.
withDefaults(defineProps<{ groups: Group[]; users: User[]; pendingIds?: number[] }>(), {
  pendingIds: () => [],
})
const emit = defineEmits<{
  remove: [group: Group]
  addMember: [group: Group, user: User]
  removeMember: [group: Group, user: User]
}>()
const { t } = useI18n()
</script>

<template>
  <div class="group-list">
    <p v-if="!groups.length" class="empty">{{ t('admin.groups.empty') }}</p>
    <TransitionGroup tag="div" name="card" class="cards">
      <GroupCard
        v-for="g in groups"
        :key="g.id"
        :group="g"
        :users="users"
        :pending="pendingIds.includes(g.id)"
        @remove="emit('remove', $event)"
        @add-member="(group, user) => emit('addMember', group, user)"
        @remove-member="(group, user) => emit('removeMember', group, user)"
      />
    </TransitionGroup>
  </div>
</template>

<style scoped>
.cards {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 20rem), 1fr));
  gap: var(--space-4);
}
.empty {
  padding: var(--space-6) var(--space-5);
  border: 1px dashed var(--color-border-strong);
  border-radius: var(--radius-lg);
  color: var(--color-text-muted);
  text-align: center;
}
.card-enter-active,
.card-leave-active {
  transition:
    opacity var(--duration-base) var(--ease-out),
    transform var(--duration-base) var(--ease-out);
}
.card-enter-from,
.card-leave-to {
  opacity: 0;
  transform: translateY(-6px);
}
</style>
