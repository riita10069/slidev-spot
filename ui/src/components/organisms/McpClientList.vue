<script setup lang="ts">
import type { McpClient } from '../../api/client'
import { useI18n } from '../../i18n'
import ConfirmButton from '../molecules/ConfirmButton.vue'

// The MCP clients the signed-in user allowed, latest approved first as the
// API lists them, with when each was allowed. Revoke asks first.
withDefaults(defineProps<{ clients: McpClient[]; pendingIds?: string[] }>(), { pendingIds: () => [] })
const emit = defineEmits<{ revoke: [client: McpClient] }>()
const { locale, t } = useI18n()

const dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })

function approved(client: McpClient): string {
  const at = new Date(client.approvedAt)
  return Number.isNaN(at.getTime()) ? client.approvedAt : dateFormat.format(at)
}
</script>

<template>
  <div class="mcp-client-list">
    <p v-if="clients.length === 0" class="empty">{{ t('settings.mcp.empty') }}</p>
    <TransitionGroup v-else tag="ul" name="row" class="rows">
      <li v-for="client in clients" :key="client.id" class="row">
        <span class="plug" aria-hidden="true">
          <svg viewBox="0 0 20 20" focusable="false">
            <path d="M7.5 2.75v3.5M12.5 2.75v3.5M5 6.25h10v3a5 5 0 0 1-10 0zM10 14.25v3" />
          </svg>
        </span>
        <span class="what">
          <span class="name">{{ client.name }}</span>
          <time class="when" :datetime="client.approvedAt">
            {{ t('settings.mcp.approved', { date: approved(client) }) }}
          </time>
        </span>
        <ConfirmButton
          class="revoke"
          :label="t('settings.mcp.revokeClient', { name: client.name })"
          :action="t('settings.mcp.revoke')"
          :confirm-text="t('settings.mcp.confirm')"
          :pending="pendingIds.includes(client.id)"
          @confirm="emit('revoke', client)"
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
.plug {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 2.75rem;
  height: 2.75rem;
  border-radius: var(--radius-full);
  background: color-mix(in srgb, var(--color-accent) 14%, var(--color-surface));
  color: var(--color-accent);
}
.plug svg {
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
