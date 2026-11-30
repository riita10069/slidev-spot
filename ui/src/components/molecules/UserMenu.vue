<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'

const props = withDefaults(
  defineProps<{ username: string; isAdmin?: boolean; pending?: boolean }>(),
  { isAdmin: false, pending: false },
)
const emit = defineEmits<{ signOut: [] }>()
const { t } = useI18n()
const initial = computed(() => props.username.slice(0, 1).toUpperCase())
</script>

<template>
  <nav class="user-menu">
    <RouterLink v-if="isAdmin" class="nav-link" to="/admin">{{ t('session.admin') }}</RouterLink>
    <RouterLink class="nav-link" to="/settings">{{ t('session.settings') }}</RouterLink>
    <span class="user">
      <span class="avatar" aria-hidden="true">{{ initial }}</span>
      <span class="username">{{ username }}</span>
    </span>
    <AppButton variant="secondary" :disabled="pending" @click="emit('signOut')">
      {{ t('session.signOut') }}
    </AppButton>
  </nav>
</template>

<style scoped>
.user-menu {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: var(--space-3);
  min-width: 0;
}
.nav-link {
  display: inline-flex;
  align-items: center;
  min-height: var(--touch-min);
  padding: 0 var(--space-3);
  border-radius: var(--radius-full);
  color: var(--color-text-muted);
  font-weight: var(--weight-medium);
  text-decoration: none;
  transition:
    background-color var(--duration-fast) var(--ease-out),
    color var(--duration-fast) var(--ease-out);
}
.nav-link.router-link-active {
  color: var(--color-accent);
}
.nav-link:hover {
  background: var(--color-surface-raised);
  color: var(--color-text);
}
.user {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2);
  min-width: 0;
}
.avatar {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 2.25rem;
  height: 2.25rem;
  border-radius: var(--radius-full);
  background: color-mix(in srgb, var(--color-accent) 16%, var(--color-surface));
  color: var(--color-accent);
  font-weight: var(--weight-bold);
}
.username {
  font-weight: var(--weight-medium);
}
/* On a phone the menu takes its own row under the brand: who is signed in
   on the left, the actions on the right. */
@media (max-width: 40rem) {
  .user-menu {
    flex: 1 1 100%;
  }
  .user {
    order: -1;
    margin-right: auto;
  }
}
</style>
