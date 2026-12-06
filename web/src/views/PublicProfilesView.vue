<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, onMounted, onUnmounted, ref, watch, type ComponentPublicInstance } from 'vue';
import type {
  AnnouncementConfig,
  CustomPageConfig,
  GuestbookConfig,
  HeroConfig,
  PublicProfileItem,
} from '@/core/types.js';
import type { PublicClientsConfig, PublicClientItem } from '@/core/domain/default-public-clients.js';
import type { PublicCoresConfig } from '@/core/domain/default-public-cores.js';
import type { PublicLinksConfig } from '@/core/domain/default-public-links.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { hasStoredLocale, useI18n } from '@/i18n/index.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { fetchPublicResource, fetchReleasesBatch } from '@/lib/api.js';
import { downloadDataUrlFile } from '@/utils/import-file.js';
import { usePublicProfilesQuery } from '@/queries/usePublicProfilesQuery.js';
import ProfileGrid from '@/components/public/ProfileGrid.vue';
import PublicClientsSection from '@/components/public/PublicClientsSection.vue';
import PublicCoresSection from '@/components/public/PublicCoresSection.vue';
import PublicLinksSection from '@/components/public/PublicLinksSection.vue';
import { AlertTriangle } from '@lucide/vue';
import { normalizePublicClientsConfig } from '@/core/domain/default-public-clients.js';
import { normalizePublicCoresConfig } from '@/core/domain/default-public-cores.js';
import {
  collectPublicReleaseQueries,
  mergeBatchReleaseResponse,
  type PublicReleasesMap,
} from '@/core/domain/public-release.js';
import { getProfileShareIdentifier } from '@/core/domain/profile-link.js';
import { parseCustomPageSource } from '@/utils/custom-page-source.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { renderQrCodeToCanvas, sanitizeQrFilename } from '@/utils/qrcode.js';
import { useLazyModals } from '@/composables/useLazyModal.js';
import { scheduleIdlePrefetch } from '@/utils/prefetch.js';

const isDev = import.meta.env.DEV;

const loadNodePreviewModal = () => import('@/components/modals/NodePreview/NodePreviewModal.vue');
const loadGuestbookModal = () => import('@/components/modals/GuestbookModal.vue');
const loadQuickImportModal = () => import('@/components/modals/QuickImportModal.vue');

const NodePreviewModal = defineAsyncComponent(loadNodePreviewModal);
const AnnouncementCard = defineAsyncComponent(() => import('@/components/public/AnnouncementCard.vue'));
const GuestbookModal = defineAsyncComponent(loadGuestbookModal);
const QuickImportModal = defineAsyncComponent(loadQuickImportModal);
const CustomPublicRenderer = defineAsyncComponent(() => import('@/components/public/CustomPublicRenderer.vue'));

interface PublicPageConfig {
  profileToken?: string;
  announcement?: Partial<AnnouncementConfig>;
  hero?: Partial<HeroConfig>;
  guestbook?: Partial<GuestbookConfig>;
  customPage?: Partial<CustomPageConfig>;
  defaultLocale?: string;
  [key: string]: unknown;
}

const { showToast } = useToastStore();
const { t, setLocale } = useI18n();
const {
  data: publicProfilesQueryData,
  isPending: isPublicProfilesPending,
  isFetching: isPublicProfilesFetching,
  isError: isPublicProfilesError,
  refetch: refetchPublicProfiles,
} = usePublicProfilesQuery({
  staleTime: 0,
  retry: false,
});

const publicProfiles = computed<PublicProfileItem[]>(() =>
  publicProfilesQueryData.value?.success ? publicProfilesQueryData.value.data || [] : [],
);
const config = computed<PublicPageConfig>(() =>
  publicProfilesQueryData.value?.success
    ? ((publicProfilesQueryData.value.config || {}) as PublicPageConfig)
    : {},
);
const loading = computed(() => isPublicProfilesPending.value || isPublicProfilesFetching.value);
const error = computed<string | null>(() => {
  if (loading.value) return null;
  if (isPublicProfilesError.value || (publicProfilesQueryData.value && !publicProfilesQueryData.value.success)) {
    return t('publicProfiles.fetchFailed');
  }
  return null;
});

watch(
  () => config.value.defaultLocale,
  (serverLocale) => {
    if (serverLocale && !hasStoredLocale()) {
      setLocale(serverLocale);
    }
  },
  { immediate: true },
);

const fetchPublicProfiles = () => {
  void refetchPublicProfiles();
};
const announcement = computed(() => config.value.announcement);
const heroConfig = computed<Partial<HeroConfig>>(
  () =>
    config.value.hero || {
      title1: t('publicProfiles.heroTitle1'),
      title2: t('publicProfiles.heroTitle2'),
      description: t('publicProfiles.heroDescription'),
    },
);
const guestbookConfig = computed<Partial<GuestbookConfig>>(() => config.value.guestbook || {});
const customPageConfig = computed<Partial<CustomPageConfig>>(() => config.value.customPage || {});
const parsedCustomPageSource = computed(() =>
  parseCustomPageSource(customPageConfig.value.content || '', customPageConfig.value.css || ''),
);
const isInitialLoading = computed(
  () =>
    loading.value && !error.value && publicProfiles.value.length === 0 && Object.keys(config.value || {}).length === 0,
);

const initialDocumentTitle = typeof document !== 'undefined' ? document.title : '';
const initialDescription =
  typeof document !== 'undefined'
    ? document.querySelector('meta[name="description"]')?.getAttribute('content') || ''
    : '';

const ensureDescriptionMeta = () => {
  if (typeof document === 'undefined') return null;
  let el = document.querySelector('meta[name="description"]');
  if (!el) {
    el = document.createElement('meta');
    el.setAttribute('name', 'description');
    document.head.appendChild(el);
  }
  return el;
};

const applyCustomPageDocumentMeta = () => {
  if (typeof document === 'undefined') return;
  if (customPageConfig.value.enabled !== true) return;

  const parsed = parsedCustomPageSource.value;
  if (parsed.title) {
    document.title = parsed.title;
  }

  if (parsed.description) {
    const meta = ensureDescriptionMeta();
    meta?.setAttribute('content', parsed.description);
  }
};

const restoreCustomPageDocumentMeta = () => {
  if (typeof document === 'undefined') return;
  document.title = initialDocumentTitle;
  const meta = document.querySelector('meta[name="description"]');
  if (!meta) return;
  if (initialDescription) {
    meta.setAttribute('content', initialDescription);
  } else {
    meta.remove();
  }
};

const showGuestbookModal = ref(false);
const showQuickImportModal = ref(false);
const selectedProfileForImport = ref<PublicProfileItem | null>(null);

const handleGuestbookTrigger = () => {
  if (guestbookConfig.value && guestbookConfig.value.enabled === false) {
    showToast(t('publicProfiles.guestbookDisabled'), 'warning');
    return;
  }
  showGuestbookModal.value = true;
};

const handleGuestbookEvent = () => {
  handleGuestbookTrigger();
};

const copyLink = async (profile: PublicProfileItem) => {
  const token = config.value.profileToken || 'sub';
  const identifier = profile.shareId || getProfileShareIdentifier(profile);
  const link = `${window.location.origin}/${token}/${identifier}`;

  const copied = await copyTextToClipboard(link);
  showToast(
    copied ? t('publicProfiles.linkCopied') : t('publicProfiles.copyFailedManual'),
    copied ? 'success' : 'error',
  );
};

const copyShortLink = async (profile: PublicProfileItem) => {
  if (!profile?.shortLink) return;
  const copied = await copyTextToClipboard(profile.shortLink);
  showToast(copied ? t('public.shortLinkCopied') : t('publicProfiles.copyFailedManual'), copied ? 'success' : 'error');
};

const publicClients = ref<PublicClientsConfig | PublicClientItem[] | Record<string, unknown>>({});
const publicCores = ref<PublicCoresConfig | Record<string, unknown>>({});
const publicLinks = ref<PublicLinksConfig | Record<string, unknown>>({});
const publicClientsLoaded = ref(false);
const publicCoresLoaded = ref(false);
const publicLinksLoaded = ref(false);
const publicReleases = ref<PublicReleasesMap>({});
const fetchedReleaseKeys = new Set<string>();
let releaseIdleId: number | null = null;
let releaseTimerId: ReturnType<typeof setTimeout> | null = null;

const cancelPendingReleasesBatch = () => {
  if (releaseIdleId !== null && typeof window !== 'undefined' && 'cancelIdleCallback' in window) {
    window.cancelIdleCallback(releaseIdleId);
    releaseIdleId = null;
  }
  if (releaseTimerId !== null) {
    clearTimeout(releaseTimerId);
    releaseTimerId = null;
  }
};

const fetchCombinedPublicReleases = async () => {
  const clientsCfg = normalizePublicClientsConfig(publicClients.value);
  const coresCfg = normalizePublicCoresConfig(publicCores.value);
  const enabledClients = clientsCfg.enabled
    ? (clientsCfg.items || []).filter((item) => item.enabled !== false)
    : [];
  const enabledCores = coresCfg.enabled
    ? (coresCfg.items || []).filter((item) => item.enabled !== false)
    : [];

  const { repos, appStoreIds, keys } = collectPublicReleaseQueries(enabledClients, enabledCores, fetchedReleaseKeys);
  if (repos.length === 0 && appStoreIds.length === 0) return;
  keys.forEach((key) => fetchedReleaseKeys.add(key));

  try {
    const data = await fetchReleasesBatch({ repos, appStoreIds });
    if (data && !('errorType' in data)) {
      publicReleases.value = mergeBatchReleaseResponse(publicReleases.value, data);
    }
  } catch (e: unknown) {
    console.warn('Failed to fetch combined public releases batch', e);
  }
};

watch(
  [
    publicClientsLoaded,
    publicCoresLoaded,
    () => customPageConfig.value.enabled,
    () => error.value,
    () => isInitialLoading.value,
    publicClients,
    publicCores,
  ],
  () => {
    if (
      !publicClientsLoaded.value ||
      !publicCoresLoaded.value ||
      isInitialLoading.value ||
      error.value ||
      customPageConfig.value.enabled === true
    ) {
      return;
    }
    cancelPendingReleasesBatch();
    if (typeof window !== 'undefined' && 'requestIdleCallback' in window) {
      releaseIdleId = window.requestIdleCallback(
        () => {
          releaseIdleId = null;
          void fetchCombinedPublicReleases();
        },
        { timeout: 1500 },
      );
    } else {
      releaseTimerId = setTimeout(() => {
        releaseTimerId = null;
        void fetchCombinedPublicReleases();
      }, 200);
    }
  },
  { immediate: true },
);

const enabledClientsForImport = computed(() => {
  if (!publicClientsLoaded.value) return [];
  const normalized = normalizePublicClientsConfig(publicClients.value);
  return normalized.enabled ? (normalized.items || []).filter((item) => item.enabled !== false) : [];
});

const fetchClients = async () => {
  try {
    const data = await fetchPublicResource<PublicClientsConfig | PublicClientItem[]>(API_ENDPOINTS.CLIENTS);
    if (data?.success && data.data && (typeof data.data === 'object' || Array.isArray(data.data))) {
      publicClients.value = data.data;
    }
  } catch (e) {
    // 客户端列表属辅助信息（推荐下载），失败时保持该区块为空即可，不必打扰访客；
    // 核心订阅数据由 loadProfiles 单独处理并向访客提示。
    console.error('Failed to fetch clients', e);
  } finally {
    publicClientsLoaded.value = true;
  }
};

const fetchPublicCores = async () => {
  try {
    const data = await fetchPublicResource<PublicCoresConfig>(API_ENDPOINTS.PUBLIC_CORES);
    if (data?.success && data.data && typeof data.data === 'object') {
      publicCores.value = data.data;
    }
  } catch (e) {
    console.error('Failed to fetch public cores', e);
  } finally {
    publicCoresLoaded.value = true;
  }
};

const fetchPublicLinks = async () => {
  try {
    const data = await fetchPublicResource<PublicLinksConfig>(API_ENDPOINTS.PUBLIC_LINKS);
    if (data?.success && data.data && typeof data.data === 'object') {
      publicLinks.value = data.data;
    }
  } catch (e) {
    console.error('Failed to fetch public links', e);
  } finally {
    publicLinksLoaded.value = true;
  }
};

const RECENT_UPDATE_DAYS = 7;

const parsePublishedDate = (publishedAt?: string | number | Date | null) => {
  if (!publishedAt) return null;
  const date = new Date(publishedAt);
  return Number.isNaN(date.getTime()) ? null : date;
};

const formatReleaseUpdatedLabel = (publishedAt?: string | number | Date | null) => {
  const publishedDate = parsePublishedDate(publishedAt);
  if (!publishedDate) return '';

  const diffMs = Date.now() - publishedDate.getTime();
  if (diffMs >= 0) {
    const diffDays = Math.floor(diffMs / 86400000);
    if (diffDays === 0) return t('publicProfiles.updatedToday');
    if (diffDays <= RECENT_UPDATE_DAYS) {
      return t('publicProfiles.updatedDaysAgo', { days: diffDays });
    }
  }

  const year = publishedDate.getFullYear();
  const month = String(publishedDate.getMonth() + 1).padStart(2, '0');
  const day = String(publishedDate.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
};

const formatReleaseUpdatedTitle = (publishedAt?: string | number | Date | null) => {
  const publishedDate = parsePublishedDate(publishedAt);
  if (!publishedDate) return '';
  return t('publicProfiles.updatedAtTooltip', {
    date: publishedDate.toLocaleString(),
  });
};

const showPreviewModal = ref(false);
const previewProfileId = ref<string | null>(null);
const previewProfileName = ref('');

const handlePreview = (profile: PublicProfileItem) => {
  previewProfileId.value = profile.shareId || getProfileShareIdentifier(profile);
  previewProfileName.value = profile.name;
  showPreviewModal.value = true;
};

const handleQuickImport = (profile: PublicProfileItem) => {
  selectedProfileForImport.value = profile;
  showQuickImportModal.value = true;
};

const lazyModals = useLazyModals({
  preview: showPreviewModal,
  guestbook: showGuestbookModal,
  quickImport: showQuickImportModal,
});

const expandedQRCards = ref<Set<string>>(new Set());
const qrCanvasRefs = ref<Record<string, HTMLCanvasElement>>({});

const registerQrCanvas = (profileId: string, canvas: Element | ComponentPublicInstance | null) => {
  if (!(canvas instanceof HTMLCanvasElement)) return;
  qrCanvasRefs.value[profileId] = canvas;
};

const toggleQRCode = async (profile: PublicProfileItem) => {
  const profileId = profile.id;
  if (expandedQRCards.value.has(profileId)) {
    expandedQRCards.value.delete(profileId);
  } else {
    expandedQRCards.value.add(profileId);
    await nextTick();
    const canvas = qrCanvasRefs.value[profileId];
    if (canvas) {
      const token = config.value.profileToken || 'sub';
      const identifier = profile.shareId || getProfileShareIdentifier(profile);
      const link = `${window.location.origin}/${token}/${identifier}`;
      try {
        await renderQrCodeToCanvas(canvas, link, 200);
      } catch (err) {
        // 生成失败时卡片内是空白，访客会以为功能坏了，需给出提示
        console.error('Failed to generate QR code:', err);
        showToast(t('publicProfiles.qrGenerateFailed'), 'error');
      }
    }
  }
};

const isQRExpanded = (profileId: string) => expandedQRCards.value.has(profileId);

const downloadQRCode = (profile: PublicProfileItem) => {
  const canvas = qrCanvasRefs.value[profile.id];
  if (!canvas) return;
  downloadDataUrlFile(
    canvas.toDataURL('image/png'),
    `${sanitizeQrFilename(profile.name || 'subscription')}-qrcode.png`,
  );
  showToast(t('publicProfiles.qrDownloaded'), 'success');
};

let cancelModalPrefetch = () => {};

onMounted(() => {
  if (typeof window !== 'undefined') {
    window.addEventListener('open-guestbook', handleGuestbookEvent);
  }
  fetchClients();
  fetchPublicCores();
  fetchPublicLinks();
  cancelModalPrefetch = scheduleIdlePrefetch([
    loadNodePreviewModal,
    loadGuestbookModal,
    loadQuickImportModal,
  ]);
});

watch(
  () => [customPageConfig.value.enabled, parsedCustomPageSource.value.title, parsedCustomPageSource.value.description],
  () => {
    if (customPageConfig.value.enabled === true) {
      applyCustomPageDocumentMeta();
    } else {
      restoreCustomPageDocumentMeta();
    }
  },
  { immediate: true },
);

onUnmounted(() => {
  cancelModalPrefetch();
  cancelPendingReleasesBatch();
  if (typeof window !== 'undefined') {
    window.removeEventListener('open-guestbook', handleGuestbookEvent);
  }
  restoreCustomPageDocumentMeta();
});
</script>

<template>
  <div class="bg-transparent transition-colors duration-200 relative">
    <template v-if="isInitialLoading">
      <div class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-10 md:py-14">
        <div class="space-y-6 animate-pulse">
          <div class="h-9 w-36 rounded-md bg-active"></div>
          <div class="space-y-3">
            <div class="h-10 w-full max-w-3xl rounded-md bg-active"></div>
            <div class="h-10 w-full max-w-2xl rounded-md bg-zinc-200/70 dark:bg-zinc-800/70"></div>
            <div class="h-4 w-full max-w-4xl rounded-md bg-zinc-200/60 dark:bg-zinc-800/60"></div>
            <div class="h-4 w-full max-w-3xl rounded-md bg-zinc-200/50 dark:bg-zinc-800/50"></div>
          </div>

          <div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-6 pt-4">
            <div v-for="i in 6" :key="i" class="h-[260px] rounded-md bg-surface card-shadow border border-line"></div>
          </div>
        </div>
      </div>
    </template>

    <!-- 自定义渲染模式 -->
    <CustomPublicRenderer
      v-else-if="config.customPage?.enabled"
      :class="
        customPageConfig.useDefaultLayout !== false
          ? 'max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-10 md:py-12'
          : 'min-h-[100dvh] w-full'
      "
      :config="config"
      :content="config.customPage.content"
      :css="config.customPage.css"
      :profiles="publicProfiles"
    >
      <template #hero>
        <div class="relative pt-10 pb-10 lg:pt-16 lg:pb-14 z-10 overflow-visible">
          <div class="max-w-7xl mx-auto px-6 sm:px-8 lg:px-12">
            <h1 class="text-4xl sm:text-6xl lg:text-8xl font-black tracking-tight leading-[1.1] mb-8 break-words">
              <span class="block text-fg">{{ heroConfig.title1 }}</span>
              <span
                class="block text-3xl sm:text-5xl lg:text-7xl bg-clip-text text-transparent bg-gradient-to-r from-primary-600 via-purple-500 to-indigo-500 dark:from-primary-400 dark:via-purple-400 dark:to-indigo-400 bg-[length:200%_auto] animate-gradient pb-2 mt-2"
              >
                {{ heroConfig.title2 }}
              </span>
            </h1>
            <p class="text-base md:text-lg text-fg-subtle leading-relaxed font-medium max-w-5xl">
              {{ heroConfig.description }}
            </p>
          </div>
        </div>
      </template>

      <template #announcements>
        <div v-if="announcement && announcement.enabled" class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 mb-8">
          <AnnouncementCard :announcement="announcement" />
        </div>
      </template>

      <template #profiles>
        <div v-if="loading" aria-live="polite" role="status">
          {{ t('publicProfiles.loading') }}
        </div>
        <div v-else-if="error" role="alert">
          <p>{{ error }}</p>
          <button type="button" @click="fetchPublicProfiles">
            {{ t('publicProfiles.retry') }}
          </button>
        </div>
        <div v-else-if="publicProfiles.length === 0" role="status">
          {{ t('publicProfiles.empty') }}
        </div>
        <ProfileGrid
          v-else
          :is-qr-expanded="isQRExpanded"
          :profile-token="config.profileToken || 'sub'"
          :profiles="publicProfiles"
          @preview="handlePreview"
          @quick-import="handleQuickImport"
          @toggle-qr="toggleQRCode"
          @copy-link="copyLink"
          @download-qr="downloadQRCode"
          @register-canvas="registerQrCanvas"
        />
      </template>

      <template #guestbook>
        <button
          v-if="guestbookConfig?.enabled !== false"
          class="inline-flex items-center justify-center gap-2 px-5 py-2.5 rounded-md bg-accent text-accent-fg text-sm font-medium border border-accent hover:opacity-90 transition-opacity"
          @click="handleGuestbookTrigger"
        >
          {{ t('publicProfiles.guestbook') }}
        </button>
      </template>
    </CustomPublicRenderer>

    <!-- 默认布局模式 -->
    <template v-else>
      <div class="relative pt-10 pb-8 lg:pt-14 lg:pb-10 z-10 overflow-visible">
        <div
          class="max-w-7xl mx-auto px-6 sm:px-8 lg:px-12 grid grid-cols-1 lg:grid-cols-12 gap-8 items-center relative"
        >
          <div class="text-left relative z-10 lg:col-span-12 xl:col-span-12">
            <div
              class="inline-flex items-center gap-2 px-3 py-1 rounded-md border border-line bg-transparent mb-6 shadow-none"
            >
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
              <span class="font-mono text-xs font-medium text-fg-muted tracking-widest uppercase">{{
                t('publicProfiles.badge')
              }}</span>
            </div>

            <div v-if="isInitialLoading" class="max-w-5xl space-y-4 animate-pulse">
              <div class="h-10 w-44 rounded-md bg-elevated-card sm:h-14 sm:w-56 lg:h-16 lg:w-72"></div>
              <div class="h-10 w-56 rounded-md bg-elevated-card sm:h-14 sm:w-72 lg:h-16 lg:w-96"></div>
              <div class="h-4 w-full max-w-3xl rounded-md bg-elevated-card"></div>
              <div class="h-4 w-5/6 max-w-2xl rounded-md bg-elevated-card"></div>
            </div>

            <template v-else>
              <h1 class="text-4xl sm:text-5xl lg:text-6xl font-bold tracking-tight leading-[1.1] mb-6 break-words">
                <span class="block text-fg">
                  {{ heroConfig.title1 }}
                </span>
                <span class="block text-2xl sm:text-4xl lg:text-5xl text-fg-muted pb-2 mt-2">
                  {{ heroConfig.title2 }}
                </span>
              </h1>

              <p class="text-sm md:text-base text-fg-muted leading-relaxed max-w-4xl mb-4 break-words">
                {{ heroConfig.description }}
              </p>
            </template>
          </div>
        </div>
      </div>

      <div class="relative z-10 pt-4">
        <div class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
          <AnnouncementCard v-if="announcement && announcement.enabled" :announcement="announcement" class="mb-10" />

          <div v-if="loading" class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
            <div
              v-for="i in 6"
              :key="i"
              class="h-[260px] bg-surface card-shadow rounded-md p-6 border border-line animate-pulse"
            >
              <div class="flex items-center gap-4 mb-6">
                <div class="h-10 w-10 bg-elevated-card rounded-md"></div>
                <div class="h-5 bg-elevated-card rounded-md w-1/2"></div>
              </div>
              <div class="h-4 bg-elevated-card rounded-md w-full mb-3"></div>
              <div class="h-4 bg-elevated-card rounded-md w-5/6 mb-8"></div>
              <div class="mt-auto h-10 bg-elevated-card rounded-md"></div>
            </div>
          </div>

          <div v-else-if="error" class="text-center py-16 bg-transparent rounded-md border border-line">
            <div
              class="inline-flex items-center justify-center w-12 h-12 rounded-md border border-line bg-transparent mb-4"
            >
              <AlertTriangle class="w-6 h-6 text-status-danger" />
            </div>
            <h3 class="text-base font-semibold text-fg mb-2">
              {{ t('publicProfiles.loadFailed') }}
            </h3>
            <p class="text-xs text-fg-muted mb-6">{{ error }}</p>
            <button
              class="px-5 py-2 bg-accent hover:opacity-90 text-accent-fg text-xs font-semibold rounded-md shadow-none transition-colors"
              @click="fetchPublicProfiles"
            >
              {{ t('publicProfiles.retry') }}
            </button>
          </div>
          <div
            v-else-if="publicProfiles.length === 0"
            class="py-14 px-6 text-center text-sm text-fg-subtle bg-surface card-shadow border border-line rounded-md"
            role="status"
          >
            {{ t('publicProfiles.empty') }}
          </div>

          <div v-else-if="publicProfiles.length > 0">
            <ProfileGrid
              :is-qr-expanded="isQRExpanded"
              :profile-token="config.profileToken || 'sub'"
              :profiles="publicProfiles"
              @preview="handlePreview"
              @quick-import="handleQuickImport"
              @toggle-qr="toggleQRCode"
              @copy-link="copyLink"
              @copy-short-link="copyShortLink"
              @download-qr="downloadQRCode"
              @register-canvas="registerQrCanvas"
            />
          </div>
        </div>

        <PublicClientsSection
          v-if="!error && publicClientsLoaded"
          :format-release-updated-label="formatReleaseUpdatedLabel"
          :format-release-updated-title="formatReleaseUpdatedTitle"
          :public-clients="publicClients"
          :releases="publicReleases"
        />

        <PublicCoresSection
          v-if="!error && publicCoresLoaded"
          :format-release-updated-label="formatReleaseUpdatedLabel"
          :format-release-updated-title="formatReleaseUpdatedTitle"
          :public-cores="publicCores"
          :releases="publicReleases"
        />

        <PublicLinksSection v-if="!error && publicLinksLoaded" :public-links="publicLinks" />
      </div>
    </template>

    <NodePreviewModal
      v-if="lazyModals.preview"
      :profile-id="previewProfileId"
      :profile-name="previewProfileName"
      :show="showPreviewModal"
      :api-endpoint="API_ENDPOINTS.PUBLIC_PREVIEW"
      @update:show="showPreviewModal = $event"
    />

    <GuestbookModal v-if="lazyModals.guestbook" :config="guestbookConfig" :show="showGuestbookModal" @close="showGuestbookModal = false" />

    <QuickImportModal
      v-if="lazyModals.quickImport"
      :clients="enabledClientsForImport"
      :profile="selectedProfileForImport"
      :profile-token="config.profileToken || 'sub'"
      :show="showQuickImportModal"
      @close="showQuickImportModal = false"
    />
  </div>
</template>
