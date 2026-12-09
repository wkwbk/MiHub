<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { getActivePinia } from 'pinia';
import { Check, ChevronDown, ChevronUp, Copy, ExternalLink, QrCode, Smartphone } from '@lucide/vue';
import { utf8ToBase64 } from '@/core/utils/base64.js';
import {
  buildClientDeepLink,
  CLIENT_IMPORT_CATALOG,
  type ClientImportDefinition,
  detectDevicePlatform,
  getPlatformLabel,
  isClientAllowedByShare,
} from '@/core/domain/client-import.js';
import { shadowrocketConfigUrl as buildShadowrocketConfigUrl } from '@/core/domain/shadowrocket-links.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { renderQrCodeToCanvas } from '@/utils/qrcode.js';
import { useI18n } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import type { SubscriptionPortalPayload } from '@/utils/portal-bootstrap.js';

const props = defineProps<{
  portalData: SubscriptionPortalPayload;
}>();

const { t } = useI18n();
const activePinia = getActivePinia();
const toastStore = activePinia ? useToastStore() : null;

const qrCanvasRef = ref<HTMLCanvasElement | null>(null);
const qrRendered = ref(false);
const urlCopied = ref(false);
const srConfigCopied = ref(false);
const showAllClients = ref(false);
const detectedPlatform = ref<ReturnType<typeof detectDevicePlatform>>(null);
let copyResetTimer: ReturnType<typeof setTimeout> | null = null;

const safeName = computed(() => props.portalData.subName || props.portalData.title || 'MiHub');
const clashVergeUrl = computed(
  () =>
    `clash://install-config?url=${encodeURIComponent(props.portalData.subscriptionUrl)}&name=${encodeURIComponent(safeName.value)}`,
);
const mihomoUrl = computed(
  () =>
    `mihomo://install-config?url=${encodeURIComponent(props.portalData.subscriptionUrl)}&name=${encodeURIComponent(safeName.value)}`,
);
const shadowrocketUrl = computed(
  () =>
    `shadowrocket://add/sub://${utf8ToBase64(props.portalData.subscriptionUrl)}?remark=${encodeURIComponent(safeName.value)}`,
);
const shadowrocketFullConfigUrl = computed(() =>
  buildShadowrocketConfigUrl(props.portalData.subscriptionUrl, safeName.value),
);

const allowedClientsList = computed(() => props.portalData.shareInfo?.allowedClients || []);
const lockedTargetVal = computed(() => props.portalData.shareInfo?.lockedTarget || '');
const isPortalExpired = computed(
  () => Boolean(props.portalData.isExpired || props.portalData.expireStatus === '已到期'),
);
const hasShareClientRestriction = computed(
  () => allowedClientsList.value.length > 0 || Boolean(lockedTargetVal.value),
);

const sortedClients = computed(() => {
  const plat = detectedPlatform.value;
  return CLIENT_IMPORT_CATALOG.map((client) => ({
    client,
    href: buildClientDeepLink(client.id, props.portalData.subscriptionUrl, safeName.value) || '#',
    recommended: Boolean(plat && client.platforms.includes(plat)),
    allowed: !isPortalExpired.value && isClientAllowedByShare(client, allowedClientsList.value, lockedTargetVal.value),
  })).sort((a, b) => {
    if (a.allowed !== b.allowed) return a.allowed ? -1 : 1;
    if (a.recommended !== b.recommended) return a.recommended ? -1 : 1;
    return 0;
  });
});

function isPrimaryAllowed(group: ClientImportDefinition['group']): boolean {
  return !isPortalExpired.value && isClientAllowedByShare({ id: group, group }, allowedClientsList.value, lockedTargetVal.value);
}

async function drawQrCode(): Promise<void> {
  if (!qrCanvasRef.value || !props.portalData.subscriptionUrl) {
    qrRendered.value = false;
    return;
  }
  try {
    qrRendered.value = await renderQrCodeToCanvas(qrCanvasRef.value, props.portalData.subscriptionUrl, 128);
  } catch {
    qrRendered.value = false;
  }
}

async function copySubscriptionUrl(): Promise<void> {
  if (isPortalExpired.value) return;
  const ok = await copyTextToClipboard(props.portalData.subscriptionUrl);
  if (!ok) {
    toastStore?.showToast(t('portal.copyFailed'), 'error');
    return;
  }
  urlCopied.value = true;
  toastStore?.showToast(t('portal.subUrlCopied'), 'success');
  if (copyResetTimer) clearTimeout(copyResetTimer);
  copyResetTimer = setTimeout(() => {
    urlCopied.value = false;
    copyResetTimer = null;
  }, 1800);
}

async function copyShadowrocketFullConfig(): Promise<void> {
  if (isPortalExpired.value || !shadowrocketFullConfigUrl.value) return;
  const ok = await copyTextToClipboard(shadowrocketFullConfigUrl.value);
  if (!ok) {
    toastStore?.showToast(t('portal.copyFailed'), 'error');
    return;
  }
  srConfigCopied.value = true;
  toastStore?.showToast(t('portal.shadowrocketConfigCopied'), 'success');
}

onMounted(() => {
  detectedPlatform.value = detectDevicePlatform();
  void drawQrCode();
});
onUnmounted(() => {
  if (copyResetTimer) {
    clearTimeout(copyResetTimer);
    copyResetTimer = null;
  }
});
watch(() => props.portalData.subscriptionUrl, drawQrCode);
</script>

<template>
  <section
    aria-labelledby="portal-quick-import-heading"
    class="rounded-lg border border-line bg-surface card-shadow p-5"
  >
    <div class="grid grid-cols-1 md:grid-cols-[minmax(0,1fr)_156px] gap-4 items-stretch">
      <div class="min-w-0 flex flex-col justify-between gap-3">
        <div class="space-y-1">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 id="portal-quick-import-heading" class="text-sm font-semibold text-fg tracking-tight">
              {{ t('portal.quickImportTitle') }}
            </h2>
            <span
              v-if="detectedPlatform"
              class="inline-flex items-center gap-1 rounded border border-line bg-inset/70 px-2 py-0.5 text-[11px] font-mono text-fg-muted"
              data-testid="portal-platform-badge"
            >
              <Smartphone class="h-3 w-3 text-emerald-500" />
              {{ getPlatformLabel(detectedPlatform) }}
            </span>
          </div>
          <p class="text-xs text-fg-muted">
            {{ t('portal.quickImportDesc') }}
          </p>
        </div>

        <div class="flex flex-col sm:flex-row gap-2">
          <input
            :aria-label="t('portal.subUrlInputAria')"
            :value="portalData.subscriptionUrl"
            class="flex-1 min-w-0 rounded-md border border-line bg-inset px-3 py-2 font-mono text-xs text-fg outline-none focus:border-line-strong"
            data-testid="portal-sub-url-input"
            readonly
            type="text"
          />
          <button
            :disabled="isPortalExpired"
            class="inline-flex shrink-0 items-center justify-center gap-1.5 rounded-md border border-accent bg-accent px-3.5 py-2 text-xs font-semibold text-accent-fg hover:opacity-90 transition-opacity cursor-pointer disabled:opacity-45 disabled:pointer-events-none"
            data-testid="portal-copy-sub-url-btn"
            type="button"
            @click="copySubscriptionUrl"
          >
            <Check v-if="urlCopied" class="h-3.5 w-3.5" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ urlCopied ? t('portal.copied') : t('portal.copyLink') }}</span>
          </button>
        </div>

        <p
          v-if="isPortalExpired"
          class="rounded-md border border-status-danger-border bg-status-danger-bg px-3 py-1.5 text-[11px] text-status-danger"
          data-testid="portal-expired-banner"
        >
          {{ t('portal.expiredDisabledHint') }}
        </p>

        <div class="flex flex-wrap items-center gap-2">
          <a
            :aria-disabled="!isPrimaryAllowed('clash')"
            :class="!isPrimaryAllowed('clash') ? 'opacity-45 pointer-events-none' : ''"
            :href="isPortalExpired ? '#' : clashVergeUrl"
            :tabindex="isPrimaryAllowed('clash') ? 0 : -1"
            class="inline-flex items-center gap-1.5 rounded-md border border-line bg-inset/80 px-3 py-1.5 text-xs font-medium text-fg hover:bg-hover hover:border-line-strong transition-colors"
            data-testid="portal-import-clash-verge"
          >
            <ExternalLink class="h-3.5 w-3.5 text-fg-subtle" />
            <span>{{ t('portal.importClashVerge') }}</span>
          </a>
          <a
            :aria-disabled="!isPrimaryAllowed('clash')"
            :class="!isPrimaryAllowed('clash') ? 'opacity-45 pointer-events-none' : ''"
            :href="isPortalExpired ? '#' : mihomoUrl"
            :tabindex="isPrimaryAllowed('clash') ? 0 : -1"
            class="inline-flex items-center gap-1.5 rounded-md border border-line bg-inset/80 px-3 py-1.5 text-xs font-medium text-fg hover:bg-hover hover:border-line-strong transition-colors"
            data-testid="portal-import-mihomo"
          >
            <ExternalLink class="h-3.5 w-3.5 text-fg-subtle" />
            <span>{{ t('portal.importMihomo') }}</span>
          </a>
          <a
            :aria-disabled="!isPrimaryAllowed('shadowrocket')"
            :class="!isPrimaryAllowed('shadowrocket') ? 'opacity-45 pointer-events-none' : ''"
            :href="isPortalExpired ? '#' : shadowrocketUrl"
            :tabindex="isPrimaryAllowed('shadowrocket') ? 0 : -1"
            class="inline-flex items-center gap-1.5 rounded-md border border-line bg-inset/80 px-3 py-1.5 text-xs font-medium text-fg hover:bg-hover hover:border-line-strong transition-colors"
            data-testid="portal-import-shadowrocket"
          >
            <ExternalLink class="h-3.5 w-3.5 text-fg-subtle" />
            <span>{{ t('portal.importShadowrocket') }}</span>
          </a>
          <button
            class="inline-flex items-center gap-1 rounded-md border border-line bg-transparent px-2.5 py-1.5 text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg hover:border-line-strong transition-colors cursor-pointer"
            data-testid="portal-more-clients-toggle"
            type="button"
            @click="showAllClients = !showAllClients"
          >
            <span>{{ t('portal.moreClientsToggle', { count: CLIENT_IMPORT_CATALOG.length }) }}</span>
            <ChevronUp v-if="showAllClients" class="h-3.5 w-3.5" />
            <ChevronDown v-else class="h-3.5 w-3.5" />
          </button>
        </div>

        <p
          v-if="hasShareClientRestriction"
          class="text-[11px] text-amber-600 dark:text-amber-400"
          data-testid="portal-client-policy-hint"
        >
          {{ t('portal.shareClientRestrictedHint') }}
        </p>

        <div
          v-if="showAllClients"
          class="rounded-md border border-line bg-inset/40 p-3 space-y-2.5"
          data-testid="portal-client-grid"
        >
          <div class="grid grid-cols-2 sm:grid-cols-3 gap-2">
            <a
              v-for="item in sortedClients"
              :key="item.client.id"
              :aria-disabled="!item.allowed"
              :class="
                item.allowed
                  ? 'border-line bg-surface hover:bg-hover hover:border-line-strong text-fg'
                  : 'border-line/50 bg-inset/40 text-fg-subtle opacity-45 pointer-events-none'
              "
              :data-testid="`portal-client-${item.client.id}`"
              :href="item.allowed ? item.href : '#'"
              :tabindex="item.allowed ? 0 : -1"
              class="flex items-center justify-between gap-1.5 rounded-md border px-2.5 py-1.5 text-xs transition-colors"
            >
              <span class="truncate font-medium">{{ item.client.name }}</span>
              <span
                v-if="!item.allowed"
                class="shrink-0 rounded bg-hover px-1 py-0.5 text-[10px] text-fg-subtle"
              >
                {{ t('portal.clientDisallowedBadge') }}
              </span>
              <span
                v-else-if="item.recommended"
                class="shrink-0 rounded border border-emerald-500/30 bg-emerald-500/10 px-1 py-0.5 text-[10px] text-emerald-500"
              >
                {{ t('portal.clientRecommendedBadge') }}
              </span>
            </a>
          </div>
          <div class="flex flex-wrap items-center justify-between gap-2 border-t border-line/60 pt-2 text-[11px]">
            <span class="text-fg-muted">{{ t('portal.shadowrocketConfigHint') }}</span>
            <button
              :disabled="isPortalExpired || !isPrimaryAllowed('shadowrocket')"
              class="inline-flex items-center gap-1 rounded border border-line bg-surface px-2 py-1 text-[11px] font-medium text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer disabled:opacity-45 disabled:pointer-events-none"
              data-testid="portal-copy-sr-config-btn"
              type="button"
              @click="copyShadowrocketFullConfig"
            >
              <Check v-if="srConfigCopied" class="h-3 w-3 text-emerald-500" />
              <Copy v-else class="h-3 w-3" />
              <span>{{
                srConfigCopied ? t('portal.copied') : t('portal.copyShadowrocketConfigBtn')
              }}</span>
            </button>
          </div>
        </div>
      </div>

      <div
        class="mx-auto md:mx-0 flex w-full max-w-42 md:w-39 flex-col items-center justify-center gap-1.5 rounded-md border border-line bg-inset/60 p-2.5"
      >
        <div class="relative flex h-30 w-30 items-center justify-center overflow-hidden rounded bg-white p-1.5">
          <canvas ref="qrCanvasRef" class="h-27 w-27 block"></canvas>
          <div
            v-if="!qrRendered"
            class="absolute inset-0 flex flex-col items-center justify-center gap-1 text-neutral-400"
          >
            <QrCode class="h-7 w-7" />
          </div>
        </div>
        <span class="text-[11px] font-medium text-fg-muted">{{ t('portal.scanQrCode') }}</span>
      </div>
    </div>
  </section>
</template>
