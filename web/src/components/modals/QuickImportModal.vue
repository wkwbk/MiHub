<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue';
import type { PublicProfileItem } from '@/core/types.js';
import { getProfileLinkId } from '@/core/domain/profile-link.js';
import {
  buildClientDeepLink,
  type DevicePlatform,
  detectDevicePlatform,
  getPlatformLabel,
  URL_SCHEME_MAP,
} from '@/core/domain/client-import.js';
import {
  shadowrocketConfigUrl as buildShadowrocketConfigUrl,
  shadowrocketQrPayload,
} from '@/core/domain/shadowrocket-links.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { X } from '@lucide/vue';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Input } from '@/components/ui/input/index.js';
import { useI18n } from '@/i18n/index.js';

interface ImportClientItem {
  id: string;
  name?: string;
  description?: string;
  url?: string;
  repo?: string | null;
  icon?: string;
  platforms?: string[];
  enabled?: boolean;
}

const props = withDefaults(
  defineProps<{
    show?: boolean;
    profile?: PublicProfileItem | null;
    clients?: ImportClientItem[];
    profileToken?: string;
  }>(),
  {
    show: false,
    profile: null,
    clients: () => [],
    profileToken: 'sub',
  },
);

const emit = defineEmits<{
  close: [];
}>();
const { t } = useI18n();

// 设备检测
const detectedPlatform = ref<DevicePlatform | null>(null);
const fullConfigCopied = ref(false);

// 生成订阅链接
const getSubscriptionUrl = () => {
  if (!props.profile) return '';
  const token = props.profileToken || 'sub';
  const identifier = getProfileLinkId(props.profile);
  return `${window.location.origin}/${token}/${identifier}`;
};

const shadowrocketConfigLink = computed(() => {
  if (!props.profile) return '';
  return buildShadowrocketConfigUrl(getSubscriptionUrl(), props.profile.name);
});

const copyShadowrocketConfig = async () => {
  if (!shadowrocketConfigLink.value) return;
  fullConfigCopied.value = await copyTextToClipboard(shadowrocketConfigLink.value);
};

const openShadowrocketConfigImport = () => {
  const deepLink = shadowrocketQrPayload(getSubscriptionUrl(), 'shadowrocket-config', props.profile?.name);
  if (deepLink) {
    window.location.href = deepLink;
  }
};

const generateDeepLink = (client: ImportClientItem) => {
  return buildClientDeepLink(
    client.id,
    getSubscriptionUrl(),
    props.profile?.name || t('quickImport.defaultName'),
    t('quickImport.defaultName'),
  );
};

// 过滤支持一键导入的客户端
const supportedClients = computed(() => {
  if (!props.clients) return [];
  return props.clients.filter((client) => URL_SCHEME_MAP[client.id]);
});

// 按平台分组并排序
const groupedClients = computed(() => {
  const platform = detectedPlatform.value;
  const clients = supportedClients.value;

  if (!platform) return clients;

  // 将当前平台的客户端置顶
  const platformClients = clients.filter((c) => c.platforms?.includes(platform));
  const otherClients = clients.filter((c) => !c.platforms?.includes(platform));

  return [...platformClients, ...otherClients];
});

// 判断客户端是否为推荐（当前平台）
const isRecommended = (client: ImportClientItem) => {
  return Boolean(detectedPlatform.value && client.platforms?.includes(detectedPlatform.value));
};

// 处理客户端点击
const handleClientClick = (client: ImportClientItem) => {
  const deepLink = generateDeepLink(client);
  if (deepLink) {
    window.location.href = deepLink;
  }
};

const closeModal = () => {
  emit('close');
};

onMounted(() => {
  detectedPlatform.value = detectDevicePlatform();
});
</script>

<template>
  <Dialog :open="show" @update:open="(value) => !value && closeModal()">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0 flex-1">
            <DialogTitle>
              {{ t('quickImport.title') }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-subtle">
              {{ t('quickImport.subtitle') }}
            </p>
          </div>
          <button
            :aria-label="t('common.close')"
            class="w-8 h-8 shrink-0 flex items-center justify-center rounded-md border border-line bg-transparent text-fg-subtle hover:text-fg hover:bg-hover transition-colors"
            type="button"
            @click="closeModal"
          >
            <X class="w-4 h-4" />
          </button>
        </div>
        <div
          v-if="detectedPlatform"
          class="mt-3 flex items-center gap-2 px-3 py-2 bg-transparent border border-line rounded-md"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"></span>
          <span class="text-xs text-fg-muted">
            {{ t('quickImport.detectedPrefix') }}
            <strong class="font-mono text-fg">{{ getPlatformLabel(detectedPlatform) }}</strong>{{
              t('quickImport.detectedSuffix')
            }}
          </span>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div
          v-if="profile"
          class="mb-4 rounded-md border border-line bg-inset/60 p-3.5 text-xs space-y-2"
          data-testid="quick-import-shadowrocket-config"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <p class="font-semibold text-fg">{{ t('quickImport.shadowrocketConfigTitle') }}</p>
              <p class="mt-0.5 text-fg-muted">{{ t('quickImport.shadowrocketConfigHint') }}</p>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <button
                class="whitespace-nowrap px-2.5 py-1.5 rounded-md border border-line bg-transparent text-fg-muted hover:text-fg hover:bg-hover transition-colors"
                type="button"
                @click="copyShadowrocketConfig"
              >
                {{ fullConfigCopied ? t('quickImport.fullConfigCopied') : t('quickImport.copyFullConfig') }}
              </button>
              <button
                class="whitespace-nowrap px-2.5 py-1.5 rounded-md border border-accent bg-accent text-accent-fg font-medium hover:opacity-90 transition-opacity"
                type="button"
                @click="openShadowrocketConfigImport"
              >
                {{ t('quickImport.importShadowrocketConfig') }}
              </button>
            </div>
          </div>
          <Input
            :aria-label="t('quickImport.shadowrocketConfigTitle')"
            :model-value="shadowrocketConfigLink"
            class="h-auto px-2.5 py-1.5 font-mono text-xs"
            readonly
          />
        </div>

        <div v-if="groupedClients.length === 0" class="py-12 text-center text-sm text-fg-subtle">
          {{ t('quickImport.empty') }}
        </div>

        <div v-else class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
          <button
            v-for="client in groupedClients"
            :key="client.id"
            :class="
              isRecommended(client)
                ? 'bg-active border-line-strong'
                : 'bg-surface border-line hover:border-line-strong hover:bg-hover'
            "
            class="group relative flex flex-col items-center gap-3 p-4 rounded-md border transition-colors shadow-none cursor-pointer"
            @click="handleClientClick(client)"
          >
            <div
              v-if="isRecommended(client)"
              class="absolute top-2 right-2 inline-flex items-center gap-1 px-1.5 py-0.5 bg-accent text-accent-fg text-xs font-medium rounded-sm shadow-none"
            >
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-500"></span>
              {{ t('quickImport.recommended') }}
            </div>
            <div
              class="w-12 h-12 rounded-md flex items-center justify-center text-2xl bg-inset border border-line overflow-hidden"
            >
              <img
                v-if="client.icon && (client.icon.includes('/') || client.icon.startsWith('data:'))"
                :alt="client.name"
                :src="client.icon"
                class="w-full h-full object-cover rounded-md p-1"
                decoding="async"
                height="48"
                loading="lazy"
                width="48"
              />
              <span v-else>{{ client.icon }}</span>
            </div>
            <div class="text-center">
              <div class="text-xs font-semibold text-fg line-clamp-1">
                {{ client.name }}
              </div>
              <div class="mt-1 flex flex-wrap justify-center gap-1">
                <span
                  v-for="platform in client.platforms?.slice(0, 2)"
                  :key="platform"
                  class="text-xs font-mono px-1.5 py-0.5 rounded-sm border border-line bg-transparent text-fg-subtle"
                >
                  {{ getPlatformLabel(platform) }}
                </span>
              </div>
            </div>
          </button>
        </div>
      </div>

      <DialogFooter>
        <div class="w-full rounded-md border border-line bg-transparent px-4 py-3 text-xs text-fg-subtle">
          <div class="flex items-start gap-2.5">
            <span class="h-1.5 w-1.5 rounded-full bg-amber-500 shrink-0 mt-1.25"></span>
            <div>
              <p class="font-medium text-fg">
                {{ t('quickImport.tipsTitle') }}
              </p>
              <ul class="mt-1 space-y-1 list-disc list-inside">
                <li>{{ t('quickImport.tipInstalled') }}</li>
                <li>{{ t('quickImport.tipOpenApp') }}</li>
                <li>{{ t('quickImport.tipBrowserConfirm') }}</li>
                <li class="font-medium text-fg-muted">
                  {{ t('quickImport.tipDefaultApp') }}
                </li>
              </ul>
            </div>
          </div>
        </div>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
