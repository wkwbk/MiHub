<script lang="ts" setup>
import { computed, onUnmounted, ref, watch } from 'vue';
import { ArrowRight } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { fetchReleasesBatch } from '@/lib/api/resources.js';
import {
  collectPublicReleaseQueries,
  getClientReleaseKey,
  mergeBatchReleaseResponse,
  type PublicReleasesMap,
} from '@/core/domain/public-release.js';
import {
  CLIENT_PLATFORM_ORDER,
  CLIENT_PLATFORMS,
  normalizePublicClientsConfig,
  type PublicClientItem,
  type PublicClientsConfig,
  resolvePublicClientIcon,
} from '@/core/domain/default-public-clients.js';

interface PublicClientEntry extends PublicClientItem {
  publishedAt?: string;
}

const props = withDefaults(
  defineProps<{
    publicClients?: PublicClientsConfig | Record<string, unknown>;
    releases?: PublicReleasesMap;
    formatReleaseUpdatedLabel?: (publishedAt?: string | number | Date | null) => string;
    formatReleaseUpdatedTitle?: (publishedAt?: string | number | Date | null) => string;
  }>(),
  {
    publicClients: () => ({}),
    releases: undefined,
    formatReleaseUpdatedLabel: () => '',
    formatReleaseUpdatedTitle: () => '',
  },
);

const { t } = useI18n();

const publicClientsConfig = computed(() => normalizePublicClientsConfig(props.publicClients));
const enabledPublicClients = computed<PublicClientEntry[]>(() =>
  publicClientsConfig.value.enabled
    ? (publicClientsConfig.value.items || []).filter((item) => item.enabled !== false)
    : [],
);

const getPlatformLabel = (p: string): string => {
  const found = CLIENT_PLATFORMS.find((opt) => opt.value === p);
  return found ? found.label : p;
};

const activeClientPlatform = ref('all');
const availableClientPlatforms = computed<Array<{ value: string; label: string }>>(() => {
  const present = new Set<string>();
  enabledPublicClients.value.forEach((client) => {
    (client.platforms || []).forEach((p) => present.add(p));
  });
  const dynamicTabs = CLIENT_PLATFORM_ORDER.filter((p) => present.has(p)).map((p) => ({
    value: p,
    label: getPlatformLabel(p),
  }));
  present.forEach((p) => {
    if (!CLIENT_PLATFORM_ORDER.includes(p)) {
      dynamicTabs.push({ value: p, label: getPlatformLabel(p) });
    }
  });
  return [{ value: 'all', label: t('publicProfiles.allCategories') }, ...dynamicTabs];
});

const displayedClients = computed(() => {
  if (activeClientPlatform.value === 'all') return enabledPublicClients.value;
  return enabledPublicClients.value.filter(
    (client) => Array.isArray(client.platforms) && client.platforms.includes(activeClientPlatform.value),
  );
});

const localReleases = ref<PublicReleasesMap>({});
const fetchedClientKeys = new Set<string>();
const effectiveReleases = computed<PublicReleasesMap>(() => props.releases ?? localReleases.value);

const fetchClientReleases = async (clients: PublicClientEntry[] = []): Promise<void> => {
  const { repos, appStoreIds, keys } = collectPublicReleaseQueries(clients, [], fetchedClientKeys);
  if (keys.length === 0) return;
  keys.forEach((key) => fetchedClientKeys.add(key));

  try {
    const data = await fetchReleasesBatch({ repos, appStoreIds });
    if (data && !('errorType' in data)) {
      localReleases.value = mergeBatchReleaseResponse(localReleases.value, data);
    }
  } catch (e: unknown) {
    console.warn('Failed to fetch client releases batch', e);
  }
};

const getClientVersionLabel = (client: PublicClientEntry): string => {
  const key = getClientReleaseKey(client);
  const fetchedVersion = key ? effectiveReleases.value[key]?.version : '';
  if (fetchedVersion) return fetchedVersion;
  if (client.version) return client.version;
  if (!client.repo && client.platforms?.includes('ios')) return t('publicProfiles.appStoreVersion');
  return t('publicProfiles.stableVersion');
};

const getClientUpdatedLabel = (client: PublicClientEntry): string => {
  const key = getClientReleaseKey(client);
  const publishedAt = (key && effectiveReleases.value[key]?.publishedAt) || client?.publishedAt;
  return props.formatReleaseUpdatedLabel(publishedAt);
};

const getClientUpdatedTitle = (client: PublicClientEntry): string => {
  const key = getClientReleaseKey(client);
  const publishedAt = (key && effectiveReleases.value[key]?.publishedAt) || client?.publishedAt;
  return props.formatReleaseUpdatedTitle(publishedAt);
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
  enabledPublicClients,
  (clients) => {
    if (props.releases !== undefined || clients.length === 0) return;
    cancelPendingReleaseFetch();
    if (typeof window !== 'undefined' && 'requestIdleCallback' in window) {
      pendingIdleId = window.requestIdleCallback(
        () => {
          pendingIdleId = null;
          void fetchClientReleases(clients);
        },
        { timeout: 1500 },
      );
    } else {
      pendingTimerId = setTimeout(() => {
        pendingTimerId = null;
        void fetchClientReleases(clients);
      }, 200);
    }
  },
  { immediate: true },
);

onUnmounted(() => {
  cancelPendingReleaseFetch();
});
</script>

<template>
  <div v-if="enabledPublicClients.length > 0" class="mt-16 pt-12 pb-2 border-t border-line bg-transparent">
    <div class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
      <div class="text-center mb-8 relative">
        <div class="relative inline-flex flex-col items-center">
          <span class="font-mono text-xs font-semibold tracking-widest text-fg-muted uppercase mb-2">{{
            t('publicProfiles.clientsEyebrow')
          }}</span>
          <h2 class="text-2xl md:text-3xl font-bold text-fg tracking-tight">
            {{ t('publicProfiles.clientsTitle') }}
          </h2>
          <p class="mt-2 text-sm text-fg-muted max-w-2xl mx-auto">
            {{ t('publicProfiles.clientsDescription') }}
          </p>
        </div>
      </div>

      <div v-if="availableClientPlatforms.length > 2" class="flex flex-wrap items-center justify-center gap-2 mb-8">
        <button
          v-for="tab in availableClientPlatforms"
          :key="tab.value"
          :class="
            activeClientPlatform === tab.value
              ? 'bg-accent text-accent-fg border-accent font-semibold'
              : 'bg-surface text-fg-muted border-line hover:border-line-strong hover:text-fg'
          "
          class="px-3.5 py-1.5 rounded-md font-mono text-xs font-medium transition-colors border whitespace-nowrap"
          type="button"
          @click="activeClientPlatform = tab.value"
        >
          {{ tab.label }}
        </button>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 auto-rows-fr gap-4">
        <div
          v-for="client in displayedClients"
          :key="client.id || client.name"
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
                      resolvePublicClientIcon(client) &&
                      (resolvePublicClientIcon(client).includes('/') ||
                        resolvePublicClientIcon(client).startsWith('data:') ||
                        resolvePublicClientIcon(client).startsWith('http'))
                    "
                    :alt="client.name"
                    :src="resolvePublicClientIcon(client)"
                    class="w-full h-full object-contain rounded-md p-1"
                    decoding="async"
                    height="40"
                    loading="lazy"
                    width="40"
                  />
                  <span v-else>{{ client.icon || client.name?.slice(0, 1) || '💻' }}</span>
                </div>

                <div class="flex-1 min-w-0">
                  <div class="flex items-center justify-between gap-2 mb-1.5">
                    <h3 class="text-sm font-semibold text-fg truncate">
                      {{ client.name }}
                    </h3>
                  </div>
                  <div v-if="client.platforms && client.platforms.length > 0" class="flex flex-wrap gap-1 mb-2">
                    <span
                      v-for="platform in client.platforms"
                      :key="platform"
                      class="inline-flex items-center px-1.5 py-0.5 rounded-sm font-mono text-xs font-medium border border-line bg-transparent text-fg-muted"
                    >
                      {{ getPlatformLabel(platform) }}
                    </span>
                  </div>
                  <p class="text-fg-muted text-xs line-clamp-2 leading-relaxed h-9">
                    {{ client.description }}
                  </p>
                </div>
              </div>
            </div>

            <div class="bezel-card-tray mt-auto border-t border-transparent pt-2 pb-1.5 px-2">
              <div class="flex items-center gap-2 min-w-0">
                <span
                  class="font-mono text-xs text-fg-muted bg-card-inner border border-line px-2 py-0.5 rounded-sm shrink-0"
                >
                  {{ getClientVersionLabel(client) }}
                </span>
                <span
                  v-if="getClientUpdatedLabel(client)"
                  :title="getClientUpdatedTitle(client)"
                  class="font-mono text-xs text-fg-subtle truncate"
                >
                  {{ getClientUpdatedLabel(client) }}
                </span>
              </div>

              <a
                :href="client.url"
                class="font-mono text-xs font-semibold text-fg-muted hover:text-fg transition-colors flex items-center gap-1 group/link shrink-0"
                rel="noopener noreferrer"
                target="_blank"
              >
                {{ t('publicProfiles.download') }}
                <ArrowRight class="w-3.5 h-3.5 transform group-hover/link:translate-x-0.5 transition-transform" />
              </a>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
