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
import { X } from '@lucide/vue';
import { Badge } from '@/components/ui/badge/index.js';
import { Dialog, DialogBody, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { isPublicImageIcon } from '@/core/domain/public-icon.js';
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

// 生成订阅链接
const getSubscriptionUrl = () => {
  if (!props.profile) return '';
  const token = props.profileToken || 'sub';
  const identifier = getProfileLinkId(props.profile);
  return `${window.location.origin}/${token}/${identifier}`;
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
            <div class="flex items-center gap-1.5">
              <DialogTitle>
                {{ t('quickImport.title') }}
              </DialogTitle>
              <SettingHelpTip align="start" content-class="w-80" test-id="quick-import-tips-tip">
                <p class="font-medium text-fg mb-1.5">{{ t('quickImport.tipsTitle') }}</p>
                <ul class="space-y-1 list-disc list-inside text-fg-muted">
                  <li>{{ t('quickImport.tipInstalled') }}</li>
                  <li>{{ t('quickImport.tipOpenApp') }}</li>
                  <li>{{ t('quickImport.tipBrowserConfirm') }}</li>
                  <li class="font-medium text-fg">{{ t('quickImport.tipDefaultApp') }}</li>
                </ul>
              </SettingHelpTip>
            </div>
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

      <DialogBody class="p-0 sm:p-0">
        <div v-if="groupedClients.length === 0" class="px-4 py-12 text-center text-sm text-fg-subtle">
          {{ t('quickImport.empty') }}
        </div>

        <div v-else class="overflow-hidden">
          <div
            class="-mb-px grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 [&>*]:border-r [&>*]:border-b [&>*]:border-line-subtle max-sm:[&>*:nth-child(2n)]:border-r-0 sm:max-md:[&>*:nth-child(3n)]:border-r-0 md:[&>*:nth-child(4n)]:border-r-0"
          >
            <button
              v-for="client in groupedClients"
              :key="client.id"
              :class="isRecommended(client) ? 'bg-active/40 hover:bg-hover' : 'bg-transparent hover:bg-hover'"
              class="group relative flex w-full flex-col items-center justify-center gap-3 rounded-none px-4 pt-9 pb-6 text-center transition-colors shadow-none cursor-pointer"
              type="button"
              @click="handleClientClick(client)"
            >
              <Badge v-if="isRecommended(client)" class="absolute top-2.5 right-3" size="xs" variant="solid">
                {{ t('quickImport.recommended') }}
              </Badge>
              <img
                v-if="isPublicImageIcon(client.icon)"
                :alt="client.name"
                :src="client.icon"
                class="block size-11 shrink-0 rounded-md object-contain object-center"
                decoding="async"
                height="44"
                loading="lazy"
                width="44"
              />
              <span v-else class="flex size-11 shrink-0 items-center justify-center text-2xl leading-none">
                {{ client.icon }}
              </span>
              <div class="w-full min-w-0 text-center">
                <div class="line-clamp-1 text-xs font-semibold text-fg">
                  {{ client.name }}
                </div>
                <div class="mt-1.5 flex flex-wrap justify-center gap-1">
                  <span
                    v-for="platform in client.platforms?.slice(0, 2)"
                    :key="platform"
                    class="rounded-sm border border-line bg-transparent px-1.5 py-0.5 font-mono text-xs text-fg-subtle"
                  >
                    {{ getPlatformLabel(platform) }}
                  </span>
                </div>
              </div>
            </button>
          </div>
        </div>
      </DialogBody>
    </DialogContent>
  </Dialog>
</template>
