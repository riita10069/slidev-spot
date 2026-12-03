<script setup lang="ts">
import type { ShareLink } from '../../api/client'
import { useI18n } from '../../i18n'
import ConfirmButton from '../molecules/ConfirmButton.vue'

// A deck's live share links, newest first as the API lists them, each with
// when it expires, what it shows (a version, or the latest version) and when
// it was made. Revoke asks first.
withDefaults(defineProps<{ links: ShareLink[]; pendingIds?: number[] }>(), { pendingIds: () => [] })
const emit = defineEmits<{ revoke: [link: ShareLink] }>()
const { locale, t } = useI18n()

const dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' })

function kind(link: ShareLink): string {
  return link.version === 'latest' ? t('share.links.kind.latest') : t('share.links.kind.version', { n: link.version })
}

function format(at: string): string {
  const d = new Date(at)
  return Number.isNaN(d.getTime()) ? at : dateFormat.format(d)
}
</script>

<template>
  <div class="share-link-list">
    <p v-if="links.length === 0" class="empty">{{ t('share.links.empty') }}</p>
    <TransitionGroup v-else tag="ul" name="row" class="rows">
      <li v-for="link in links" :key="link.id" class="row">
        <span class="mark" aria-hidden="true">
          <svg viewBox="0 0 20 20" focusable="false">
            <path d="M8.5 11.5a3.25 3.25 0 0 0 4.6 0l2.6-2.6a3.25 3.25 0 0 0-4.6-4.6l-.9.9" />
            <path d="M11.5 8.5a3.25 3.25 0 0 0-4.6 0l-2.6 2.6a3.25 3.25 0 0 0 4.6 4.6l.9-.9" />
          </svg>
        </span>
        <span class="what">
          <span class="line">
            <time class="expires" :datetime="link.expiresAt">
              {{ t('share.links.expires', { date: format(link.expiresAt) }) }}
            </time>
            <span class="kind">{{ kind(link) }}</span>
          </span>
          <time class="created" :datetime="link.createdAt">
            {{ t('share.links.created', { date: format(link.createdAt) }) }}
          </time>
        </span>
        <ConfirmButton
          class="revoke"
          :label="t('share.links.revokeLink', { kind: kind(link), date: format(link.expiresAt) })"
          :action="t('share.links.revoke')"
          :confirm-text="t('share.links.confirm')"
          :pending="pendingIds.includes(link.id)"
          @confirm="emit('revoke', link)"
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
  padding: var(--space-3) 0;
  border-bottom: 1px solid var(--color-border);
}
.row:last-child {
  border-bottom: 0;
}
.mark {
  display: inline-grid;
  place-items: center;
  flex: none;
  width: 2.75rem;
  height: 2.75rem;
  border-radius: var(--radius-full);
  background: color-mix(in srgb, var(--color-accent) 14%, var(--color-surface));
  color: var(--color-accent);
}
.mark svg {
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
  flex: 1 1 10rem;
  flex-direction: column;
  gap: var(--space-1);
  min-width: 0;
}
.line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-1) var(--space-2);
}
.expires {
  font-weight: var(--weight-medium);
  line-height: 1.4;
}
.kind {
  padding: 0 var(--space-2);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-full);
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  line-height: 1.6;
  white-space: nowrap;
}
.created {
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
