<template>
  <p class="status-message" role="status">
    <svg class="icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
      <circle cx="10" cy="10" r="8.25" />
      <path d="M6.5 10.25l2.5 2.5 4.5-5" />
    </svg>
    <span><slot /></span>
  </p>
</template>

<style scoped>
/* The success twin of FormError: says that a change went through. */
.status-message {
  display: flex;
  align-items: flex-start;
  gap: var(--space-2);
  padding: var(--space-3) var(--space-4);
  border-radius: var(--radius-md);
  background: color-mix(in srgb, var(--color-success) 10%, var(--color-surface));
  color: var(--color-success);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  line-height: 1.5;
}
.icon {
  flex: none;
  width: 1.25rem;
  height: 1.25rem;
  margin-top: 0.0625rem;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.75;
  stroke-linecap: round;
  stroke-linejoin: round;
}
</style>
