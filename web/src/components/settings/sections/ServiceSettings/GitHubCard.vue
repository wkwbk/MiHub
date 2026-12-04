<script setup lang="ts">
import { computed } from 'vue';
import { GitBranch } from '@lucide/vue';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { useI18n } from '@/i18n/index.js';
import type { GitHubConfig } from '@/core/types.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    settings: AppSettingsConfig;
    highlightedFocusId?: string;
  }>(),
  {
    highlightedFocusId: '',
  },
);

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const githubConfig = computed<GitHubConfig>(() => props.settings.github || {});
const hasSavedToken = computed(() => Boolean(githubConfig.value.hasToken));
const hasEnvToken = computed(() => Boolean(githubConfig.value.hasEnvToken));
const isClearingToken = computed(() => Boolean(githubConfig.value.clearToken));

function updateGitHub(patch: Partial<GitHubConfig>): void {
  emit('update:settings', {
    ...props.settings,
    github: {
      ...githubConfig.value,
      ...patch,
    },
  });
}

function updateToken(value: string): void {
  updateGitHub({
    token: value,
    clearToken: false,
  });
}

function toggleClearToken(): void {
  const nextClear = !isClearingToken.value;
  updateGitHub({
    token: nextClear ? '' : githubConfig.value.token || '',
    clearToken: nextClear,
  });
}

function updateProxy(value: string | number): void {
  updateGitHub({
    proxy: String(value ?? ''),
  });
}

const tokenPlaceholder = computed(() => {
  if (isClearingToken.value) {
    return t('settings.githubTokenClearPlaceholder');
  }
  if (hasSavedToken.value) {
    return t('settings.githubTokenSavedPlaceholder');
  }
  if (hasEnvToken.value) {
    return t('settings.githubTokenEnvFallbackPlaceholder');
  }
  return t('settings.githubTokenPlaceholder');
});

const statusBadgeText = computed(() => {
  if (hasSavedToken.value && !isClearingToken.value) {
    return t('settings.githubTokenSaved');
  }
  if (hasEnvToken.value) {
    return t('settings.githubTokenEnvConfigured');
  }
  return '';
});
</script>

<template>
  <SettingCard
    id="setting-github"
    :class="highlightedFocusId === 'setting-github' ? 'ring-1 ring-line-strong' : ''"
    :description="t('settings.githubDesc')"
    :title="t('settings.githubTitle')"
  >
    <template #icon>
      <GitBranch class="h-4 w-4" />
    </template>

    <div class="space-y-4">
      <SecretInput
        :hint="t('settings.githubTokenHint')"
        :model-value="githubConfig.token || ''"
        :placeholder="tokenPlaceholder"
        input-id="github-token-input"
        :label="t('settings.githubTokenLabel')"
        @update:model-value="updateToken"
      >
        <template v-if="statusBadgeText || hasSavedToken" #labelAction>
          <div class="flex items-center gap-2 shrink-0">
            <span
              v-if="statusBadgeText"
              class="text-[11px] font-mono text-status-success"
              data-testid="github-token-status"
            >
              {{ statusBadgeText }}
            </span>
            <button
              v-if="hasSavedToken"
              class="shrink-0 text-[11px] text-status-danger hover:underline"
              data-testid="github-token-clear-btn"
              type="button"
              @click="toggleClearToken"
            >
              {{ isClearingToken ? t('settings.githubTokenUndoClear') : t('settings.githubTokenClearAction') }}
            </button>
          </div>
        </template>
      </SecretInput>

      <div class="space-y-1.5">
        <Label for="github-proxy-input">{{ t('settings.githubProxyLabel') }}</Label>
        <Input
          id="github-proxy-input"
          :model-value="githubConfig.proxy || ''"
          :placeholder="t('settings.githubProxyPlaceholder')"
          class="font-mono text-xs"
          @update:model-value="updateProxy"
        />
        <p class="text-xs text-fg-muted leading-relaxed">
          {{ t('settings.githubProxyHint') }}
        </p>
      </div>
    </div>
  </SettingCard>
</template>
