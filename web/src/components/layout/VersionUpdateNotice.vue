<script lang="ts" setup>
import { computed, inject, ref } from 'vue';
import { piniaSymbol, type Pinia } from 'pinia';
import { Bell } from '@lucide/vue';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { useI18n } from '@/i18n/index.js';
import { useVersionStore } from '@/stores/useVersionStore.js';

const props = withDefaults(
  defineProps<{
    roundedClass?: string;
    withFocusRing?: boolean;
  }>(),
  {
    roundedClass: 'rounded-md',
    withFocusRing: false,
  },
);

const { t } = useI18n();
const open = ref(false);
const pinia = inject<Pinia | null>(piniaSymbol, null);
const versionStore = pinia ? useVersionStore(pinia) : null;

const versionReleaseInfo = computed(() => versionStore?.latestRelease ?? null);
const hasUpdate = computed(() => Boolean(versionStore?.hasUpdate && versionReleaseInfo.value));
const showUpdateBadge = computed(() => Boolean(versionStore?.showUpdateNotice && versionReleaseInfo.value));
const currentVersion = computed(() => versionStore?.currentVersion ?? '');

const triggerLabel = computed(() =>
  showUpdateBadge.value && versionReleaseInfo.value
    ? t('notices.updateAvailable', { version: versionReleaseInfo.value.tag_name })
    : t('nav.notifications'),
);

const triggerBtnClass = computed(() => {
  const classes = [
    'relative',
    'nav-action-btn',
    props.roundedClass,
    open.value ? 'nav-action-btn-active' : 'nav-action-btn-neutral',
  ];
  if (props.withFocusRing) classes.push('nav-action-focus');
  return classes;
});

function handleOpenChangelog(): void {
  open.value = false;
  versionStore?.openModal();
}

function handleDismiss(): void {
  versionStore?.dismissUpdateNotice();
  open.value = false;
}
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <button
        :aria-label="triggerLabel"
        :class="triggerBtnClass"
        :title="triggerLabel"
        data-testid="version-update-notice-trigger"
        type="button"
      >
        <Bell class="h-4 w-4" />
        <span
          v-if="showUpdateBadge"
          aria-hidden="true"
          class="absolute top-1.5 right-1.5 h-2 w-2 rounded-full bg-amber-500 ring-2 ring-[var(--surface-chrome)]"
          data-testid="version-update-badge"
        ></span>
      </button>
    </PopoverTrigger>

    <PopoverContent
      :side-offset="8"
      align="end"
      class="w-80 max-w-[calc(100vw-1.5rem)] p-0 overflow-hidden"
      data-testid="version-update-notice"
    >
      <div class="px-3.5 py-2.5 border-b border-line flex items-center justify-between gap-2">
        <span class="text-xs font-semibold text-fg">{{ t('notices.title') }}</span>
        <span v-if="currentVersion" class="text-[11px] font-mono text-fg-subtle">v{{ currentVersion }}</span>
      </div>

      <div class="p-3.5">
        <template v-if="hasUpdate && versionReleaseInfo">
          <p class="text-xs font-semibold font-mono text-fg flex items-center gap-2">
            <span class="h-1.5 w-1.5 rounded-full bg-amber-500 shrink-0"></span>
            {{
              t('notices.updateAvailable', {
                version: versionReleaseInfo.tag_name,
              })
            }}
          </p>
          <p class="mt-1 text-xs text-fg-muted leading-relaxed">
            {{ t('notices.currentVersion', { version: currentVersion }) }}
          </p>
          <div class="mt-3 pt-2.5 border-t border-line-subtle flex items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-3">
              <button
                class="inline-flex items-center text-xs font-mono font-medium text-fg underline decoration-line-strong underline-offset-4 hover:text-fg-muted transition-colors cursor-pointer"
                type="button"
                @click="handleOpenChangelog"
              >
                {{ t('actions.viewChangelog') }}
              </button>
              <a
                v-if="versionReleaseInfo.html_url"
                :href="versionReleaseInfo.html_url"
                class="inline-flex items-center text-xs font-mono font-medium text-fg-muted underline decoration-line underline-offset-4 hover:text-fg transition-colors"
                rel="noopener noreferrer"
                target="_blank"
              >
                {{ t('actions.viewReleaseNotes') }}
              </a>
            </div>
            <button
              v-if="showUpdateBadge"
              class="rounded-md border border-line bg-transparent px-2 py-1 text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0 cursor-pointer"
              data-testid="version-update-dismiss"
              type="button"
              @click="handleDismiss"
            >
              {{ t('actions.gotIt') }}
            </button>
          </div>
        </template>

        <div v-else class="py-3 text-center">
          <p class="text-xs font-medium text-fg-muted">{{ t('notices.empty') }}</p>
          <p class="mt-1 text-[11px] text-fg-subtle">{{ t('notices.upToDate') }}</p>
        </div>
      </div>
    </PopoverContent>
  </Popover>
</template>
