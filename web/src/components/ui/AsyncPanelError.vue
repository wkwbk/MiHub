<script lang="ts" setup>
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();

const handleReload = () => {
  window.location.reload();
};
</script>

<template>
  <div class="bezel-card" data-testid="async-panel-error" role="alert">
    <div class="bezel-card-inner px-6 py-10 text-center">
      <p class="text-xs text-fg-subtle mb-3">{{ t('common.routeLoadError') }}</p>
      <button
        class="h-7 px-3 rounded-md text-xs font-medium border border-line bg-surface text-fg hover:bg-hover hover:border-line-strong transition-colors cursor-pointer"
        type="button"
        @click="handleReload"
      >
        {{ t('common.reload') }}
      </button>
    </div>
  </div>
</template>
