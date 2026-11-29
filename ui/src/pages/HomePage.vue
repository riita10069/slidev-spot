<script setup lang="ts">
import AppHeading from '../components/atoms/AppHeading.vue'
import FormError from '../components/atoms/FormError.vue'
import EmptyState from '../components/molecules/EmptyState.vue'
import UserMenu from '../components/molecules/UserMenu.vue'
import AppHeader from '../components/organisms/AppHeader.vue'
import PageLayout from '../components/templates/PageLayout.vue'
import { useI18n } from '../i18n'
import { currentUser, useSignOut } from '../session'

const { t } = useI18n()
const { signingOut, signOutFailed, signOut } = useSignOut()
</script>

<template>
  <PageLayout>
    <template #header>
      <AppHeader>
        <UserMenu
          v-if="currentUser"
          :username="currentUser.username"
          :is-admin="currentUser.role === 'admin'"
          :pending="signingOut"
          @sign-out="signOut"
        />
      </AppHeader>
    </template>
    <FormError v-if="signOutFailed" class="notice">{{ t('session.signOutFailed') }}</FormError>
    <AppHeading :level="1" size="3xl" class="title">{{ t('home.title') }}</AppHeading>
    <EmptyState
      :title="t('home.empty.title')"
      :description="t('home.empty.description')"
      command="npx slidev-spot publish"
    />
  </PageLayout>
</template>

<style scoped>
.notice {
  margin-bottom: var(--space-5);
}
.title {
  margin-bottom: var(--space-6);
}
</style>
