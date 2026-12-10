<script lang="ts" setup>
import { computed, inject } from 'vue';
import { piniaSymbol, type Pinia } from 'pinia';
import { useI18n } from '@/i18n/index.js';
import { useVersionStore } from '@/stores/useVersionStore.js';

const { t } = useI18n();
const pinia = inject<Pinia | null>(piniaSymbol, null);
const versionStore = pinia ? useVersionStore(pinia) : null;

const showUpdateNotice = computed(() => Boolean(versionStore?.showUpdateNotice));
const versionReleaseInfo = computed(() => versionStore?.latestRelease ?? null);
const currentVersion = computed(() => versionStore?.currentVersion ?? '');
</script>

<template>
  <div
    v-if="showUpdateNotice && versionReleaseInfo"
    class="app-page-container pt-4"
    data-testid="version-update-notice"
  >
    <div class="rounded-md border border-line bg-surface card-shadow px-4 py-3 text-fg">
      <div class="flex items-start justify-between gap-4">
        <div class="space-y-1">
          <p class="text-sm font-semibold text-fg flex items-center gap-2 font-mono">
            <span class="h-1.5 w-1.5 rounded-full bg-amber-500 shrink-0"></span>
            {{
              t('notices.updateAvailable', {
                version: versionReleaseInfo.tag_name,
              })
            }}
          </p>
          <p class="text-xs sm:text-sm text-fg-muted font-mono">
            {{ t('notices.currentVersion', { version: currentVersion }) }}
          </p>
          <div class="flex flex-wrap items-center gap-3 pt-0.5">
            <button
              class="inline-flex items-center gap-1.5 text-xs sm:text-sm font-mono font-medium text-fg underline decoration-line-strong underline-offset-4 hover:text-fg-muted transition-colors cursor-pointer"
              type="button"
              @click="versionStore?.openModal()"
            >
              {{ t('actions.viewChangelog') }}
            </button>
            <a
              v-if="versionReleaseInfo.html_url"
              :href="versionReleaseInfo.html_url"
              class="inline-flex items-center gap-2 text-xs sm:text-sm font-mono font-medium text-fg-muted underline decoration-line underline-offset-4 hover:text-fg transition-colors"
              rel="noopener noreferrer"
              target="_blank"
            >
              {{ t('actions.viewReleaseNotes') }}
            </a>
          </div>
        </div>
        <button
          class="rounded-md border border-line bg-transparent px-2.5 py-1 text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0 cursor-pointer"
          type="button"
          @click="versionStore?.dismissUpdateNotice()"
        >
          {{ t('actions.gotIt') }}
        </button>
      </div>
    </div>
  </div>
</template>
