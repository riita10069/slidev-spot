<script setup lang="ts">
import AppHeading from '../components/atoms/AppHeading.vue'
import EmptyState from '../components/molecules/EmptyState.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'

const { t } = useI18n()
</script>

<template>
  <PageLayout>
    <template #header>
      <AppHeader />
    </template>
    <AppHeading :level="1" size="3xl" class="title">{{ t('home.title') }}</AppHeading>
    <EmptyState
      :title="t('home.empty.title')"
      :description="t('home.empty.description')"
      command="npx slidev-spot publish"
    />
  </PageLayout>
</template>

<style scoped>
.title {
  margin-bottom: var(--space-6);
}
</style>
