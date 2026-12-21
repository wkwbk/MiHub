<script lang="ts" setup>
import { computed, onUnmounted, ref, watch } from 'vue';
import { ArrowRight } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { fetchReleasesBatch } from '@/lib/api/resources.js';
import {
  collectPublicReleaseQueries,
  getCoreReleaseKey,
  mergeBatchReleaseResponse,
  type PublicReleasesMap,
} from '@/core/domain/public-release.js';
import {
  normalizePublicCoresConfig,
  PUBLIC_CORE_CATEGORIES,
  type PublicCoreItem,
  type PublicCoresConfig,
  resolvePublicCoreIcon,
} from '@/core/domain/default-public-cores.js';

interface PublicCoreEntry extends PublicCoreItem {
  repo?: string;
}

const props = withDefaults(
  defineProps<{
    publicCores?: PublicCoresConfig | Record<string, unknown>;
    releases?: PublicReleasesMap;
    formatReleaseUpdatedLabel?: (publishedAt?: string | number | Date | null) => string;
    formatReleaseUpdatedTitle?: (publishedAt?: string | number | Date | null) => string;
  }>(),
  {
    publicCores: () => ({}),
    releases: undefined,
    formatReleaseUpdatedLabel: () => '',
    formatReleaseUpdatedTitle: () => '',
  },
);

const { t } = useI18n();

const publicCoresConfig = computed(() => normalizePublicCoresConfig(props.publicCores));
const enabledPublicCores = computed<PublicCoreEntry[]>(() =>
  publicCoresConfig.value.enabled ? (publicCoresConfig.value.items || []).filter((item) => item.enabled !== false) : [],
);

const activeCoreCategory = ref('all');
const availableCoreCategories = computed<Array<{ value: string; label: string }>>(() => {
  const present = new Set(enabledPublicCores.value.map((item) => item.category || 'other'));
  const dynamicTabs = PUBLIC_CORE_CATEGORIES.filter((cat) => present.has(cat.value)).map((cat) => ({
    value: cat.value,
    label: t(cat.labelKey),
  }));
  return [{ value: 'all', label: t('publicProfiles.allCategories') }, ...dynamicTabs];
});

const displayedPublicCores = computed(() => {
  if (activeCoreCategory.value === 'all') return enabledPublicCores.value;
  return enabledPublicCores.value.filter((item) => (item.category || 'other') === activeCoreCategory.value);
});

const getCoreCategoryLabel = (category?: string): string => {
  const found = PUBLIC_CORE_CATEGORIES.find((cat) => cat.value === category);
  return found ? t(found.labelKey) : category || t('publicCores.categories.other');
};

const getLinkHostname = (rawUrl: string): string => {
  try {
    return new URL(rawUrl).hostname.replace(/^www\./, '');
  } catch {
    return rawUrl || '';
  }
};

const localReleases = ref<PublicReleasesMap>({});
const fetchedCoreKeys = new Set<string>();
const effectiveReleases = computed<PublicReleasesMap>(() => props.releases ?? localReleases.value);

const fetchCoreReleases = async (cores: PublicCoreEntry[] = []): Promise<void> => {
  const { repos, keys } = collectPublicReleaseQueries([], cores, fetchedCoreKeys);
  if (repos.length === 0) return;
  keys.forEach((key) => fetchedCoreKeys.add(key));

  try {
    const data = await fetchReleasesBatch({ repos });
    if (data && !('errorType' in data)) {
      localReleases.value = mergeBatchReleaseResponse(localReleases.value, data);
    }
  } catch (e: unknown) {
    console.warn('Failed to fetch core releases batch', e);
  }
};

const getCoreVersionLabel = (core: PublicCoreEntry): string => {
  const key = getCoreReleaseKey(core);
  const version = key ? effectiveReleases.value[key]?.version : '';
  return version || getLinkHostname(core.url);
};

const getCoreUpdatedLabel = (core: PublicCoreEntry): string => {
  const key = getCoreReleaseKey(core);
  return key ? props.formatReleaseUpdatedLabel(effectiveReleases.value[key]?.publishedAt) : '';
};

const getCoreUpdatedTitle = (core: PublicCoreEntry): string => {
  const key = getCoreReleaseKey(core);
  return key ? props.formatReleaseUpdatedTitle(effectiveReleases.value[key]?.publishedAt) : '';
};

let pendingIdleId: number | null = null;
let pendingTimerId: ReturnType<typeof setTimeout> | null = null;

const cancelPendingReleaseFetch = (): void => {
  if (pendingIdleId !== null && typeof window !== 'undefined' && 'cancelIdleCallback' in window) {
    window.cancelIdleCallback(pendingIdleId);
    pendingIdleId = null;
  }
  if (pendingTimerId !== null) {
    clearTimeout(pendingTimerId);
    pendingTimerId = null;
  }
};

watch(
  enabledPublicCores,
  (cores) => {
    if (props.releases !== undefined || cores.length === 0) return;
    cancelPendingReleaseFetch();
    if (typeof window !== 'undefined' && 'requestIdleCallback' in window) {
      pendingIdleId = window.requestIdleCallback(
        () => {
          pendingIdleId = null;
          void fetchCoreReleases(cores);
        },
        { timeout: 2000 },
      );
    } else {
      pendingTimerId = setTimeout(() => {
        pendingTimerId = null;
        void fetchCoreReleases(cores);
      }, 300);
    }
  },
  { immediate: true },
);

onUnmounted(() => {
  cancelPendingReleaseFetch();
});
</script>

<template>
  <div v-if="enabledPublicCores.length > 0" class="mt-16 pt-12 pb-2 border-t border-line bg-transparent">
    <div class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
      <div class="text-center mb-8 relative">
        <div class="relative inline-flex flex-col items-center">
          <span class="font-mono text-xs font-semibold tracking-widest text-fg-muted uppercase mb-2">{{
            t('publicProfiles.coresEyebrow')
          }}</span>
          <h2 class="text-2xl md:text-3xl font-bold text-fg tracking-tight">
            {{ t('publicProfiles.coresTitle') }}
          </h2>
          <p class="mt-2 text-sm text-fg-muted max-w-2xl mx-auto">
            {{ t('publicProfiles.coresDescription') }}
          </p>
        </div>
      </div>

      <div v-if="availableCoreCategories.length > 2" class="flex flex-wrap items-center justify-center gap-2 mb-8">
        <button
          v-for="tab in availableCoreCategories"
          :key="tab.value"
          :class="
            activeCoreCategory === tab.value
              ? 'bg-accent text-accent-fg border-accent font-semibold'
              : 'bg-surface text-fg-muted border-line hover:border-line-strong hover:text-fg'
          "
          class="px-3.5 py-1.5 rounded-md font-mono text-xs font-medium transition-colors border whitespace-nowrap"
          type="button"
          @click="activeCoreCategory = tab.value"
        >
          {{ tab.label }}
        </button>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 auto-rows-fr gap-4">
        <div
          v-for="core in displayedPublicCores"
          :key="core.id || core.name"
          class="group relative h-full hover:z-10"
        >
          <div class="bezel-card bezel-card-interactive relative flex h-full flex-col">
            <div class="bezel-card-inner flex-1 p-4">
              <div class="flex items-start gap-3.5">
                <div
                  class="bezel-well h-10 w-10 flex items-center justify-center text-xl shadow-none shrink-0 overflow-hidden"
                >
                  <img
                    v-if="
                      resolvePublicCoreIcon(core) &&
                      (resolvePublicCoreIcon(core).includes('/') ||
                        resolvePublicCoreIcon(core).startsWith('data:') ||
                        resolvePublicCoreIcon(core).startsWith('http'))
                    "
                    :alt="core.name"
                    :src="resolvePublicCoreIcon(core)"
                    class="w-full h-full object-contain rounded-md p-1"
                    decoding="async"
                    height="40"
                    loading="lazy"
                    width="40"
                  />
                  <span v-else>{{ core.icon || core.name?.slice(0, 1) || '⚙️' }}</span>
                </div>

                <div class="flex-1 min-w-0">
                  <div class="flex items-center justify-between gap-2 mb-1.5">
                    <h3 class="text-sm font-semibold text-fg truncate">
                      {{ core.name }}
                    </h3>
                    <span
                      class="inline-flex items-center px-1.5 py-0.5 rounded-md font-mono text-xs font-medium border border-line bg-transparent text-fg-muted shrink-0"
                    >
                      {{ getCoreCategoryLabel(core.category) }}
                    </span>
                  </div>
                  <div v-if="core.tags && core.tags.length > 0" class="flex flex-wrap gap-1 mb-2">
                    <span
                      v-for="tag in core.tags"
                      :key="tag"
                      class="inline-flex items-center px-1.5 py-0.5 rounded-md font-mono text-xs font-medium border border-line bg-transparent text-fg-muted"
                    >
                      {{ tag }}
                    </span>
                  </div>
                  <p class="text-fg-muted text-xs line-clamp-2 leading-relaxed h-9">
                    {{ core.description }}
                  </p>
                </div>
              </div>
            </div>

            <div class="bezel-card-tray mt-auto border-t border-transparent pt-2 pb-1.5 px-2">
              <div class="flex items-center gap-2 min-w-0">
                <span
                  :title="getCoreVersionLabel(core)"
                  class="font-mono text-xs text-fg-muted bg-card-inner border border-line px-2 py-0.5 rounded-md truncate max-w-35 shrink-0"
                >
                  {{ getCoreVersionLabel(core) }}
                </span>
                <span
                  v-if="getCoreUpdatedLabel(core)"
                  :title="getCoreUpdatedTitle(core)"
                  class="font-mono text-xs text-fg-subtle truncate"
                >
                  {{ getCoreUpdatedLabel(core) }}
                </span>
              </div>

              <a
                :href="core.url"
                class="font-mono text-xs font-semibold text-fg-muted hover:text-fg transition-colors flex items-center gap-1 group/link shrink-0"
                rel="noopener noreferrer"
                target="_blank"
              >
                {{ t('publicProfiles.viewRepo') }}
                <ArrowRight class="w-3.5 h-3.5 transform group-hover/link:translate-x-0.5 transition-transform" />
              </a>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
