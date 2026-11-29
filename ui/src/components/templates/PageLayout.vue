<template>
  <div class="page-layout">
    <slot name="header" />
    <main class="main">
      <slot />
    </main>
  </div>
</template>

<style scoped>
.page-layout {
  display: flex;
  flex-direction: column;
  min-height: 100vh;
}
.main {
  flex: 1;
  width: 100%;
  max-width: var(--content-max);
  margin: 0 auto;
  padding: var(--space-8) var(--space-6) var(--space-9);
}
@media (max-width: 40rem) {
  .main {
    padding: var(--space-6) var(--space-4) var(--space-8);
  }
}
</style>
