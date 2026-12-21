<script lang="ts" setup>
import { Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();
</script>

<template>
  <div aria-live="polite" class="bezel-card" data-testid="async-panel-loading" role="status">
    <div class="bezel-card-inner px-6 py-10 text-center text-xs text-fg-muted">
      <Loader2 class="mx-auto mb-2 h-5 w-5 animate-spin text-fg-muted" />
      <span>{{ t('common.loading') }}</span>
    </div>
  </div>
</template>
