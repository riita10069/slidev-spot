<script setup lang="ts">
import type { ApiToken } from '../../api/client'
import { useI18n } from '../../i18n'
import ConfirmButton from '../molecules/ConfirmButton.vue'

// The signed-in user's API tokens, newest first as the API lists them, with
// when each was created. Revoke asks first.
withDefaults(defineProps<{ tokens: ApiToken[]; pendingIds?: number[] }>(), { pendingIds: () => [] })
const emit = defineEmits<{ revoke: [token: ApiToken] }>()
const { locale, t } = useI18n()

const dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })

function created(token: ApiToken): string {
  const at = new Date(token.createdAt)
  return Number.isNaN(at.getTime()) ? token.createdAt : dateFormat.format(at)
}
</script>

<template>
  <div class="token-list">
    <p v-if="tokens.length === 0" class="empty">{{ t('settings.tokens.empty') }}</p>
    <TransitionGroup v-else tag="ul" name="row" class="rows">
      <li v-for="token in tokens" :key="token.id" class="row">
        <span class="key" aria-hidden="true">
          <svg viewBox="0 0 20 20" focusable="false">
            <circle cx="7" cy="10" r="3.25" />
            <path d="M10.25 10h7M15 10v2.75M17.25 10v2" />
          </svg>
        </span>
        <span class="what">
          <span class="name">{{ token.name }}</span>
          <time class="when" :datetime="token.createdAt">
            {{ t('settings.tokens.created', { date: created(token) }) }}
          </time>
        </span>
        <ConfirmButton
          class="revoke"
          :label="t('settings.tokens.revokeToken', { name: token.name })"
          :action="t('settings.tokens.revoke')"
          :confirm-text="t('settings.tokens.confirm')"
          :pending="pendingIds.includes(token.id)"
          @confirm="emit('revoke', token)"
        />
      </li>
    </TransitionGroup>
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
.key {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 2.75rem;
  height: 2.75rem;
  border-radius: var(--radius-full);
  background: color-mix(in srgb, var(--color-accent) 14%, var(--color-surface));
  color: var(--color-accent);
}
.key svg {
  width: 1.25rem;
  height: 1.25rem;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.75;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.what {
  display: flex;
  flex: 1 1 8rem;
  flex-direction: column;
  gap: var(--space-1);
  min-width: 0;
}
.name {
  overflow-wrap: anywhere;
  font-size: var(--text-lg);
  font-weight: var(--weight-medium);
  line-height: 1.3;
}
.when {
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  line-height: 1.5;
}
.revoke {
  margin-left: auto;
}
.empty {
  color: var(--color-text-muted);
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
