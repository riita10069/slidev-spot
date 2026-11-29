<script setup lang="ts">
import { computed } from 'vue'
import type { User } from '../../api/client'
import { useI18n } from '../../i18n'
import ConfirmButton from '../molecules/ConfirmButton.vue'

// The users with their roles; an SSO account is tagged, as a local account
// can have the same username. Remove asks first; the only admin cannot be
// removed (the server refuses it too, with last_admin).
const props = withDefaults(
  defineProps<{ users: User[]; currentUserId?: number | null; pendingIds?: number[] }>(),
  { currentUserId: null, pendingIds: () => [] },
)
const emit = defineEmits<{ remove: [user: User] }>()
const { t } = useI18n()

const onlyAdmin = computed(() => {
  const admins = props.users.filter((u) => u.role === 'admin')
  return admins.length === 1 ? admins[0]!.id : null
})
</script>

<template>
  <div class="user-list">
    <TransitionGroup tag="ul" name="row" class="rows">
      <li v-for="user in users" :key="user.id" class="row">
        <span class="avatar" aria-hidden="true">{{ user.username.slice(0, 1).toUpperCase() }}</span>
        <span class="who">
          <span class="username">{{ user.username }}</span>
          <span class="tags">
            <span class="role" :class="`role-${user.role}`">{{ user.role === 'admin' ? t('admin.role.admin') : t('admin.role.user') }}</span>
            <span v-if="user.source === 'sso'" class="sso">{{ t('admin.users.sso') }}</span>
            <span v-if="user.id === currentUserId" class="you">{{ t('admin.users.you') }}</span>
          </span>
        </span>
        <ConfirmButton
          class="remove"
          :label="t('admin.removeUser', { name: user.username })"
          :disabled="user.id === onlyAdmin"
          :pending="pendingIds.includes(user.id)"
          :describedby="user.id === onlyAdmin ? 'only-admin-hint' : undefined"
          @confirm="emit('remove', user)"
        />
      </li>
    </TransitionGroup>
    <p v-if="onlyAdmin !== null" id="only-admin-hint" class="hint">{{ t('admin.users.onlyAdmin') }}</p>
  </div>
</template>

<style scoped>
.rows {
  margin: 0;
  padding: 0;
  list-style: none;
}
.row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-3) var(--space-4);
  padding: var(--space-4) 0;
  border-bottom: 1px solid var(--color-border);
}
.row:last-child {
  border-bottom: 0;
}
.avatar {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 2.75rem;
  height: 2.75rem;
  border-radius: var(--radius-full);
  background: color-mix(in srgb, var(--color-accent) 14%, var(--color-surface));
  color: var(--color-accent);
  font-weight: var(--weight-bold);
}
.who {
  display: flex;
  flex: 1 1 6rem;
  flex-direction: column;
  gap: var(--space-1);
  min-width: 0;
}
/* Usernames are ASCII identifiers: break them anywhere rather than one
   word per line. */
.username {
  word-break: break-all;
  font-size: var(--text-lg);
  font-weight: var(--weight-medium);
  line-height: 1.3;
}
.tags {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2);
}
.role,
.sso,
.you {
  padding: 0.125rem var(--space-3);
  border-radius: var(--radius-full);
  font-size: var(--text-sm);
  line-height: 1.5;
}
.role-admin {
  background: color-mix(in srgb, var(--color-accent) 14%, var(--color-surface));
  color: var(--color-accent);
  font-weight: var(--weight-medium);
}
.role-user,
.you {
  background: var(--color-surface-raised);
  color: var(--color-text-muted);
}
/* An outline, not a fill, so it does not read as a second role. */
.sso {
  padding: calc(0.125rem - 1px) calc(var(--space-3) - 1px);
  border: 1px solid var(--color-border-strong);
  color: var(--color-text-muted);
  font-weight: var(--weight-medium);
}
.remove {
  margin-left: auto;
}
.hint {
  margin-top: var(--space-3);
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  line-height: 1.5;
}
.row-enter-active,
.row-leave-active {
  transition:
    opacity var(--duration-base) var(--ease-out),
    transform var(--duration-base) var(--ease-out);
}
.row-enter-from,
.row-leave-to {
  opacity: 0;
  transform: translateY(-6px);
}
</style>
