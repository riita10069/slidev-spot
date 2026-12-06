<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { kpiEntries, kpiKinds, type KpiWeek } from '../../api/client'
import { useI18n } from '../../i18n'

// The weekly usage, for admins: one row a week, the newest first (weeks
// come oldest first, as the API sends them, and the last one is the
// current week). A row holds the three KPIs and the operations total, so
// the table fits the screen; pressing a week opens, under it, its
// operations by kind split into screen, CLI and MCP. The newest week with
// operations starts open. When nothing was counted in any week it says so
// instead.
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

// The weeks whose operations are open; the newest week with any to begin.
const opened = ref(new Set(rows.value.filter((w) => w.operations > 0).slice(0, 1).map((w) => w.week)))
function toggle(week: string) {
  const next = new Set(opened.value)
  if (!next.delete(week)) next.add(week)
  opened.value = next
}
const detailId = (week: string) => `${id}-${week}`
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
            <th scope="col" class="week">{{ t('admin.kpis.week') }}</th>
            <th scope="col" class="kpi">{{ t('admin.kpis.decksPublished') }}</th>
            <th scope="col" class="kpi">{{ t('admin.kpis.decksOpened') }}</th>
            <th scope="col" class="kpi">{{ t('admin.kpis.share') }}</th>
            <th scope="col" class="total">{{ t('admin.kpis.operations') }}</th>
          </tr>
        </thead>
        <tbody>
          <template v-for="(w, i) in rows" :key="w.week">
            <tr class="week-row" :class="{ open: opened.has(w.week), last: i === rows.length - 1 }">
              <th scope="row" class="week">
                <button
                  v-if="w.operations > 0"
                  type="button"
                  class="toggle"
                  :aria-expanded="opened.has(w.week)"
                  :aria-controls="detailId(w.week)"
                  @click="toggle(w.week)"
                >
                  <svg class="chevron" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
                    <path d="M8 5.5l4.5 4.5L8 14.5" />
                  </svg>
                  <span class="label">
                    <span class="start">{{ start(w.start) }}</span>
                    <span class="key">{{ w.week }}</span>
                    <span v-if="w.week === current" class="this-week">{{ t('admin.kpis.thisWeek') }}</span>
                    <span class="visually-hidden">{{ t('admin.kpis.byKind') }}</span>
                  </span>
                </button>
                <span v-else class="label quiet">
                  <span class="start">{{ start(w.start) }}</span>
                  <span class="key">{{ w.week }}</span>
                  <span v-if="w.week === current" class="this-week">{{ t('admin.kpis.thisWeek') }}</span>
                </span>
              </th>
              <td class="kpi published" :data-label="t('admin.kpis.decksPublished')">{{ format(w.decks_published) }}</td>
              <td class="kpi opened" :data-label="t('admin.kpis.decksOpened')">{{ format(w.decks_opened) }}</td>
              <td class="kpi share" :data-label="t('admin.kpis.share')">{{ share(w.ai_client_operation_share) }}</td>
              <td class="total operations" :data-label="t('admin.kpis.operations')">{{ format(w.operations) }}</td>
            </tr>
            <tr v-if="w.operations > 0" v-show="opened.has(w.week)" :id="detailId(w.week)" class="detail">
              <td colspan="5">
                <div class="split-box">
                  <ul class="split" :aria-label="t('admin.kpis.byKindOf', { week: start(w.start) })">
                    <li v-for="kind in kpiKinds" :key="kind" class="kind" :class="kind">
                      <span class="kind-name">{{ t(`admin.kpis.kind.${kind}`) }}</span>
                      <dl>
                        <div v-for="entry in kpiEntries" :key="entry" class="entry">
                          <dt>{{ t(`admin.kpis.entry.${entry}`) }}</dt>
                          <dd class="count" :class="[`${kind}-${entry}`, { zero: w.counts[kind][entry] === 0 }]">
                            {{ format(w.counts[kind][entry]) }}
                          </dd>
                        </div>
                      </dl>
                    </li>
                  </ul>
                </div>
              </td>
            </tr>
          </template>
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
/* The five columns fit a tablet; scrolling sideways is only a fallback,
   with the week kept in view. A phone shows each week as a card instead. */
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
/* The oldest week's row, or its open counts, meet the frame's border. */
.week-row.last:not(.open) > *,
.week-row.last + .detail > td {
  border-bottom: none;
}
thead th {
  color: var(--color-text-muted);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  vertical-align: bottom;
  /* A long label wraps between words rather than widen the table. */
  white-space: normal;
}
.week {
  position: sticky;
  left: 0;
  z-index: 1;
  text-align: left;
  background: var(--color-surface);
}
tbody th.week {
  padding: 0;
}
/* The whole week cell is the button that opens its operations. */
.toggle {
  display: flex;
  align-items: flex-start;
  gap: var(--space-2);
  width: 100%;
  min-height: var(--touch-min);
  padding: var(--space-3) var(--space-4) var(--space-3) var(--space-3);
  border: 0;
  border-radius: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.toggle:focus-visible {
  outline: 2px solid var(--color-accent);
  outline-offset: -2px;
}
.chevron {
  flex: none;
  width: 1.25rem;
  height: 1.25rem;
  margin-top: 0.15rem;
  fill: none;
  stroke: var(--color-text-muted);
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
  transition: transform var(--duration-base) var(--ease-out);
}
.open .chevron {
  transform: rotate(90deg);
}
.label {
  display: block;
}
/* A week without operations has nothing to open; it lines up with the
   others all the same. */
.quiet {
  padding: var(--space-3) var(--space-4) var(--space-3) calc(var(--space-3) + 1.25rem + var(--space-2));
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
tbody tr > * {
  transition: background-color var(--duration-fast) var(--ease-out);
}
.week-row:hover > *,
.week-row.open > * {
  background: var(--color-surface-raised);
}
.week-row.open > * {
  border-bottom-color: transparent;
}
/* A week's operations: one card a kind, its screen, CLI and MCP counts
   one under the other; the six cards sit in rows of six, three or two, as
   the table's width allows, so none is left alone on a row. */
.detail > td {
  padding: 0 var(--space-4) var(--space-4);
  background: var(--color-surface-raised);
  white-space: normal;
  text-align: left;
}
.split-box {
  container-type: inline-size;
}
.split {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--space-2);
  margin: 0;
  padding: 0;
  list-style: none;
  animation: reveal var(--duration-base) var(--ease-out);
}
@container (min-width: 56rem) {
  .split {
    grid-template-columns: repeat(6, minmax(0, 1fr));
  }
}
@container (max-width: 30rem) {
  .split {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@keyframes reveal {
  from {
    opacity: 0;
    transform: translateY(-4px);
  }
}
.kind {
  padding: var(--space-3) var(--space-4);
  border-radius: var(--radius-sm);
  background: var(--color-surface);
}
.kind-name {
  display: block;
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
}
dl {
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
  margin: var(--space-2) 0 0;
}
.entry {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  gap: var(--space-3);
}
dt {
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  white-space: nowrap;
}
dd {
  margin: 0;
  white-space: nowrap;
  font-size: var(--text-md);
  font-weight: var(--weight-medium);
}
dd.zero {
  color: var(--color-text-subtle);
  font-weight: var(--weight-regular);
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
/* A phone: each week is a card, its week on top and the four figures
   two by two under their own labels, so nothing is squeezed or scrolled. */
@media (max-width: 40rem) {
  .scroll {
    overflow: hidden;
  }
  table,
  tbody,
  tbody th,
  tbody td {
    display: block;
  }
  thead {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
  }
  tr.week-row {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    border-bottom: 1px solid var(--color-border);
  }
  .week-row.last:not(.open),
  .week-row.last + .detail,
  .week-row.open {
    border-bottom: none;
  }
  .week-row > * {
    border-bottom: none;
  }
  .week-row > th.week {
    grid-column: 1 / -1;
    position: static;
  }
  .week-row > td {
    padding: var(--space-1) var(--space-3) var(--space-3) calc(var(--space-3) + 1.25rem + var(--space-2));
    text-align: left;
  }
  .week-row > td::before {
    content: attr(data-label);
    display: block;
    color: var(--color-text-muted);
    font-size: var(--text-sm);
    font-weight: var(--weight-regular);
    white-space: normal;
  }
  .toggle {
    padding: var(--space-3);
  }
  .quiet {
    padding: var(--space-3) var(--space-3) var(--space-3) calc(var(--space-3) + 1.25rem + var(--space-2));
  }
  tr.detail {
    display: block;
    border-bottom: 1px solid var(--color-border);
  }
  .detail > td {
    padding: 0 var(--space-3) var(--space-3);
    border-bottom: none;
  }
  .kind {
    padding: var(--space-2);
  }
  /* A count too long for its card goes under its label. */
  .entry {
    flex-wrap: wrap;
    column-gap: var(--space-2);
  }
}
</style>
