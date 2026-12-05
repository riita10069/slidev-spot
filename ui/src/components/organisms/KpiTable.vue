<script setup lang="ts">
import { computed, useId } from 'vue'
import { kpiEntries, kpiKinds, type KpiWeek } from '../../api/client'
import { useI18n } from '../../i18n'

// The weekly usage, for admins: one row a week, the newest first (weeks
// come oldest first, as the API sends them, and the last one is the
// current week). The three KPIs come first, then the operations total and
// each kind of operation split into screen, CLI and MCP. The table scrolls
// sideways when it is wider than the screen, with the week column kept in
// view, so no label wraps or is cut. When nothing was counted in any week
// it says so instead.
const props = defineProps<{ weeks: KpiWeek[] }>()
const { locale, t } = useI18n()
const id = useId()

const numberFormat = new Intl.NumberFormat(locale)
const percent = new Intl.NumberFormat(locale, { style: 'percent', minimumFractionDigits: 1, maximumFractionDigits: 1 })
const startFormat = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' })

const format = (n: number) => numberFormat.format(n)
const share = (s: number | null) => (s === null ? '—' : percent.format(s))

// A YYYY-MM-DD Monday in UTC, as the viewer writes dates, or as given if it
// is not one.
function start(date: string): string {
  const d = new Date(`${date}T00:00:00Z`)
  return /^\d{4}-\d{2}-\d{2}$/.test(date) && !Number.isNaN(d.getTime()) ? startFormat.format(d) : date
}

const current = computed(() => props.weeks.at(-1)?.week)
const rows = computed(() => [...props.weeks].reverse())
const empty = computed(() => props.weeks.every((w) => w.operations === 0))
</script>

<template>
  <div v-if="empty" class="kpi-table empty">
    <p class="empty-title">{{ t('admin.kpis.empty') }}</p>
    <p class="empty-hint">{{ t('admin.kpis.emptyHint') }}</p>
  </div>
  <div v-else class="kpi-table">
    <div class="scroll" role="region" :aria-labelledby="`${id}-caption`" tabindex="0">
      <table>
        <caption :id="`${id}-caption`" class="visually-hidden">{{ t('admin.kpis.caption') }}</caption>
        <thead>
          <tr>
            <th scope="col" rowspan="2" class="week">{{ t('admin.kpis.week') }}</th>
            <th scope="col" rowspan="2" class="kpi">{{ t('admin.kpis.decksPublished') }}</th>
            <th scope="col" rowspan="2" class="kpi">{{ t('admin.kpis.decksOpened') }}</th>
            <th scope="col" rowspan="2" class="kpi">{{ t('admin.kpis.share') }}</th>
            <th scope="col" rowspan="2" class="total">{{ t('admin.kpis.operations') }}</th>
            <th v-for="kind in kpiKinds" :key="kind" scope="colgroup" colspan="3" class="kind" :class="kind">
              {{ t(`admin.kpis.kind.${kind}`) }}
            </th>
          </tr>
          <tr>
            <template v-for="kind in kpiKinds" :key="kind">
              <th
                v-for="(entry, i) in kpiEntries"
                :key="entry"
                scope="col"
                class="entry"
                :class="{ first: i === 0 }"
              >
                {{ t(`admin.kpis.entry.${entry}`) }}
              </th>
            </template>
          </tr>
        </thead>
        <tbody>
          <tr v-for="w in rows" :key="w.week">
            <th scope="row" class="week">
              <span class="start">{{ start(w.start) }}</span>
              <span class="key">{{ w.week }}</span>
              <span v-if="w.week === current" class="this-week">{{ t('admin.kpis.thisWeek') }}</span>
            </th>
            <td class="kpi published">{{ format(w.decks_published) }}</td>
            <td class="kpi opened">{{ format(w.decks_opened) }}</td>
            <td class="kpi share">{{ share(w.ai_client_operation_share) }}</td>
            <td class="total operations">{{ format(w.operations) }}</td>
            <template v-for="kind in kpiKinds" :key="kind">
              <td
                v-for="(entry, i) in kpiEntries"
                :key="entry"
                class="count"
                :class="[`${kind}-${entry}`, { first: i === 0, zero: w.counts[kind][entry] === 0 }]"
              >
                {{ format(w.counts[kind][entry]) }}
              </td>
            </template>
          </tr>
        </tbody>
      </table>
    </div>
    <p class="note">{{ t('admin.kpis.note') }}</p>
  </div>
</template>

<style scoped>
.kpi-table {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  min-width: 0;
}
.empty {
  padding: var(--space-5);
  border: 1px dashed var(--color-border-strong);
  border-radius: var(--radius-md);
}
.empty-title {
  font-size: var(--text-lg);
  font-weight: var(--weight-medium);
}
.empty-hint {
  margin-top: var(--space-1);
  color: var(--color-text-muted);
}
.scroll {
  overflow-x: auto;
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  background: var(--color-surface);
  overscroll-behavior-x: contain;
}
.scroll:focus-visible {
  outline: 2px solid var(--color-accent);
  outline-offset: 2px;
}
table {
  width: 100%;
  border-collapse: separate;
  border-spacing: 0;
  font-variant-numeric: tabular-nums;
}
th,
td {
  padding: var(--space-3) var(--space-4);
  white-space: nowrap;
  text-align: right;
  border-bottom: 1px solid var(--color-border);
}
tbody tr:last-child > * {
  border-bottom: none;
}
thead th {
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  vertical-align: bottom;
}
thead th.kind {
  text-align: center;
  color: var(--color-text);
}
/* A hairline before each kind, so its three entries read as one group. */
.kind,
.first {
  border-left: 1px solid var(--color-border);
}
/* The week stays in view while the counts scroll under it. */
.week {
  position: sticky;
  left: 0;
  z-index: 1;
  text-align: left;
  background: var(--color-surface);
  box-shadow: 1px 0 0 var(--color-border);
}
.start {
  display: block;
  font-size: var(--text-md);
  font-weight: var(--weight-medium);
}
.key {
  display: block;
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  font-weight: var(--weight-regular);
}
.this-week {
  display: block;
  color: var(--color-accent);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
}
/* The three KPIs are the figures to read first: large and strong. */
td.kpi {
  font-size: var(--text-lg);
  font-weight: var(--weight-bold);
}
td.total {
  font-size: var(--text-md);
  font-weight: var(--weight-medium);
}
td.count {
  color: var(--color-text);
}
td.count.zero {
  color: var(--color-text-subtle);
}
tbody tr > * {
  transition: background-color var(--duration-fast) var(--ease-out);
}
tbody tr:hover > * {
  background: var(--color-surface-raised);
}
.note {
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  max-width: 48rem;
}
.visually-hidden {
  position: absolute;
  width: 1px;
  height: 1px;
  margin: -1px;
  padding: 0;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
  border: 0;
}
@media (max-width: 40rem) {
  th,
  td {
    padding: var(--space-3);
  }
}
</style>
