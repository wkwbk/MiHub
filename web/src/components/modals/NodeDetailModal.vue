<script lang="ts" setup>
import { computed, nextTick, ref, watch } from 'vue';
import { Check, Copy, Download, QrCode, X } from '@lucide/vue';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import {
  buildFallbackNodeDetail,
  fetchNodeDetail,
  type NodeDetailResult,
  type NodeDetailTarget,
} from '@/utils/node-detail.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { downloadDataUrlFile } from '@/utils/import-file.js';
import { renderQrCodeToCanvas, sanitizeQrFilename } from '@/utils/qrcode.js';
import { formatInspectCountryDisplay } from '@/composables/manual-nodes/country-display.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import {
  getIpFamily,
  isDualStackDirectInspect,
  type NodeInspectInfo,
  normalizeCountryCode,
  normalizeIp,
} from '@/composables/manual-nodes/filters.js';

interface NetworkDisplayItem {
  key: string;
  label: string;
  display: string;
  copyable: boolean;
  flagCode?: string;
}

const props = withDefaults(
  defineProps<{
    show?: boolean;
    node?: NodeDetailTarget | string | null;
    inspectInfo?: NodeInspectInfo | null;
  }>(),
  {
    show: false,
    node: null,
    inspectInfo: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();
const { showToast } = useToastStore();
const { t } = useI18n();

const activeTab = ref<'structured' | 'yaml' | 'json' | 'qrcode'>('structured');
const copiedKey = ref('');
const remoteDetail = ref<NodeDetailResult | null>(null);
const isLoadingDetail = ref(false);
const qrCanvasRef = ref<HTMLCanvasElement | null>(null);
let detailLoadSeq = 0;
let qrLoadSeq = 0;

const detail = computed(() => remoteDetail.value ?? buildFallbackNodeDetail(props.node));
const displayedYaml = computed(() => detail.value.formattedYaml);

watch(
  [() => props.show, () => props.node],
  async ([visible, node]) => {
    const seq = ++detailLoadSeq;
    remoteDetail.value = null;
    if (!visible || !node) {
      isLoadingDetail.value = false;
      return;
    }
    isLoadingDetail.value = true;
    try {
      const resolved = await fetchNodeDetail(node);
      if (seq === detailLoadSeq) {
        remoteDetail.value = resolved;
      }
    } finally {
      if (seq === detailLoadSeq) {
        isLoadingDetail.value = false;
      }
    }
  },
  { immediate: true },
);

watch(
  [activeTab, () => props.show, () => detail.value.rawUrl, qrCanvasRef],
  async ([tab, visible, rawUrl, canvas]) => {
    const seq = ++qrLoadSeq;
    if (tab === 'qrcode' && !rawUrl) {
      activeTab.value = 'structured';
      return;
    }
    if (!visible || tab !== 'qrcode' || !rawUrl || !canvas) return;
    await nextTick();
    if (!qrCanvasRef.value || seq !== qrLoadSeq) return;
    try {
      await renderQrCodeToCanvas(qrCanvasRef.value, rawUrl);
    } catch (err) {
      if (seq !== qrLoadSeq) return;
      console.error('QR Code generation failed', err);
      showToast(t('qr.generateFailed'), 'error');
    }
  },
  { immediate: true },
);

const downloadNodeQrCode = (): void => {
  if (!qrCanvasRef.value) return;
  const filename = sanitizeQrFilename(detail.value.name || 'node-qrcode');
  downloadDataUrlFile(qrCanvasRef.value.toDataURL('image/png'), `${filename}.png`);
};

const networkItems = computed<NetworkDisplayItem[]>(() => {
  const info = props.inspectInfo;
  if (!info) return [];
  const items: NetworkDisplayItem[] = [];
  const cdnProvider = typeof info.cdnProvider === 'string' ? info.cdnProvider : '';
  const asn = typeof info.asn === 'string' ? info.asn : '';
  const org = typeof info.org === 'string' ? info.org : '';
  const entryCode = normalizeCountryCode(typeof info.countryCode === 'string' ? info.countryCode : '');
  const exitCode = normalizeCountryCode(typeof info.exitCountryCode === 'string' ? info.exitCountryCode : '');
  const exitAsn = typeof info.exitAsn === 'string' ? info.exitAsn : '';
  const exitOrg = typeof info.exitOrg === 'string' ? info.exitOrg : '';
  const entryIp = typeof info.ip === 'string' ? info.ip.trim() : '';
  const exitIp = typeof info.exitIp === 'string' ? info.exitIp.trim() : '';
  const isRelay = Boolean(info.isRelay || info.networkType === 'relay');
  const isSameIpDirect =
    !isRelay &&
    info.networkType !== 'cdn' &&
    Boolean(entryIp && exitIp && normalizeIp(entryIp) === normalizeIp(exitIp));
  const entryFamily = getIpFamily(entryIp);
  const exitFamily = getIpFamily(exitIp);
  const isDualStackDirect = isDualStackDirectInspect(info);

  if (isRelay) {
    let reason = '';
    if (info.relayReason === 'country_mismatch' && entryCode && exitCode) {
      reason = t('manualNodes.relayReasonCrossRegion', { from: entryCode, to: exitCode });
    } else if (info.relayReason === 'asn_mismatch') {
      reason = t('manualNodes.relayReasonCrossAsn');
    } else if (info.relayReason === 'subnet_mismatch') {
      reason = t('manualNodes.relayReasonCrossSubnet');
    } else if (info.relayReason === 'cn_entry' || entryCode === 'CN') {
      reason = t('manualNodes.relayReasonCnEntry');
    }
    const routeText = reason ? `${t('manualNodes.badgeRelay')} (${reason})` : t('manualNodes.badgeRelay');
    items.push({ key: 'network.type', label: t('manualNodes.routeLabel'), display: routeText, copyable: false });
  } else if (info.networkType && info.networkType !== 'unknown') {
    const directSuffixParts = [
      info.relayReason === 'verified_direct' ? t('manualNodes.routeVerifiedDirect') : '',
      isDualStackDirect ? t('manualNodes.dualStackLabel') : '',
    ].filter(Boolean);
    const typeText =
      info.networkType === 'cdn'
        ? `${t('manualNodes.badgeCdn')}${cdnProvider && cdnProvider !== 'CDN' ? ` (${cdnProvider})` : ''}`
        : directSuffixParts.length > 0
          ? `${t('manualNodes.badgeDirect')} (${directSuffixParts.join(' · ')})`
          : t('manualNodes.badgeDirect');
    items.push({ key: 'network.type', label: t('manualNodes.routeLabel'), display: typeText, copyable: false });
  }

  const hasExit = !isSameIpDirect && Boolean(exitIp || exitCode);
  if (hasExit) {
    if (info.ip) {
      items.push({
        key: 'network.entryIp',
        label: isDualStackDirect ? `IPv${entryFamily}` : t('manualNodes.entryIp'),
        display: info.ip,
        copyable: true,
      });
    }
    if (entryCode) {
      const formatted = formatInspectCountryDisplay({
        countryCode: entryCode,
        country: info.country,
        flag: info.flag,
      });
      items.push({
        key: 'network.entryRegion',
        label: t('manualNodes.entryRegion'),
        display: `${formatted.name} (${formatted.code})`,
        copyable: false,
        flagCode: entryCode,
      });
    }
    if (asn) {
      items.push({ key: 'network.entryAsn', label: t('manualNodes.entryAsn'), display: asn, copyable: true });
    }
    if (org) {
      items.push({ key: 'network.entryOrg', label: t('manualNodes.entryOrg'), display: org, copyable: false });
    }

    if (info.exitIp) {
      items.push({
        key: 'network.exitIp',
        label: isDualStackDirect ? `IPv${exitFamily}` : t('manualNodes.exitIp'),
        display: info.exitIp,
        copyable: true,
      });
    }
    if (exitCode) {
      const formatted = formatInspectCountryDisplay({
        countryCode: exitCode,
        country: info.exitCountry,
        flag: info.exitFlag,
      });
      items.push({
        key: 'network.exitRegion',
        label: t('manualNodes.exitRegion'),
        display: `${formatted.name} (${formatted.code})`,
        copyable: false,
        flagCode: exitCode,
      });
    }
    if (exitAsn) {
      items.push({ key: 'network.exitAsn', label: t('manualNodes.exitAsn'), display: exitAsn, copyable: true });
    }
    if (exitOrg) {
      items.push({ key: 'network.exitOrg', label: t('manualNodes.exitOrg'), display: exitOrg, copyable: false });
    }
    return items;
  }

  if (info.ip) {
    items.push({ key: 'network.ip', label: t('manualNodes.resolvedIp'), display: info.ip, copyable: true });
  }
  if (isRelay) {
    items.push({
      key: 'network.country',
      label: t('manualNodes.entryRegion'),
      display: `${t('manualNodes.badgeRelay')} (${info.country || entryCode || 'CN'})`,
      copyable: false,
    });
  } else if (entryCode) {
    const formatted = formatInspectCountryDisplay({
      countryCode: entryCode,
      country: info.country,
      flag: info.flag,
    });
    items.push({
      key: 'network.country',
      label: t('manualNodes.entryRegion'),
      display: `${formatted.name} (${formatted.code})`,
      copyable: false,
      flagCode: entryCode,
    });
  }
  if (asn) {
    items.push({ key: 'network.asn', label: 'ASN', display: asn, copyable: true });
  }
  if (org) {
    items.push({ key: 'network.org', label: 'ISP / Org', display: org, copyable: false });
  }
  return items;
});

const sectionTitleMap: Record<string, string> = {
  basic: 'nodeDetail.sectionBasic',
  network: 'nodeDetail.sectionNetwork',
  auth: 'nodeDetail.sectionAuth',
  transport: 'nodeDetail.sectionTransport',
  security: 'nodeDetail.sectionSecurity',
  extra: 'nodeDetail.sectionExtra',
};

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      activeTab.value = 'structured';
      copiedKey.value = '';
    }
  },
);

const copyText = async (text: string, key: string): Promise<void> => {
  if (!text) return;
  const copied = await copyTextToClipboard(text);
  if (copied) {
    copiedKey.value = key;
    showToast(t('notices.copied'), 'success');
    setTimeout(() => {
      if (copiedKey.value === key) {
        copiedKey.value = '';
      }
    }, 1500);
  } else {
    showToast(t('notices.copyFailed'), 'error');
  }
};

const closeModal = (): void => {
  emit('update:show', false);
};
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <div class="flex min-w-0 items-center gap-2.5">
              <span
                class="inline-flex shrink-0 items-center rounded-sm border border-line-strong bg-active px-2 py-0.5 text-xs font-mono font-semibold uppercase tracking-wide text-fg"
              >
                {{ detail.protocol }}
              </span>
              <DialogTitle class="truncate">
                {{ detail.name || t('nodeDetail.title') }}
              </DialogTitle>
            </div>
            <p
              v-if="detail.server"
              :title="`${detail.server}:${detail.port}`"
              class="mt-1 truncate font-mono text-xs text-fg-muted"
            >
              {{ detail.server }}<span v-if="detail.port !== ''">:</span>{{ detail.port }}
            </p>
          </div>
          <button
            :aria-label="t('nodeDetail.close')"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line hover:bg-hover hover:text-fg"
            type="button"
            @click="closeModal"
          >
            <X class="h-4 w-4" />
          </button>
        </div>
      </DialogHeader>

      <DialogBody class="py-3.5 sm:py-4">
        <div class="space-y-5">
          <Tabs v-if="detail.parsed || detail.rawUrl" v-model="activeTab">
            <TabsList data-testid="node-detail-tabs" variant="modal">
              <TabsTrigger value="structured" variant="modal">
                {{ t('nodeDetail.tabStructured') }}
              </TabsTrigger>
              <TabsTrigger v-if="detail.parsed" value="yaml" variant="modal">
                {{ t('nodeDetail.tabYaml') }}
              </TabsTrigger>
              <TabsTrigger v-if="detail.parsed" value="json" variant="modal">
                {{ t('nodeDetail.tabJson') }}
              </TabsTrigger>
              <TabsTrigger v-if="detail.rawUrl" data-testid="node-detail-qrcode-tab" value="qrcode" variant="modal">
                <QrCode class="h-3.5 w-3.5 shrink-0" />
                {{ t('nodeDetail.tabQrCode') }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <div
            v-if="!detail.parsed && !isLoadingDetail"
            class="rounded-md border border-amber-500/30 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-300"
          >
            {{ t('nodeDetail.unsupportedNotice') }}
          </div>

          <div v-if="activeTab === 'structured'" class="space-y-4">
            <section v-if="networkItems.length > 0">
              <h4 class="mb-1.5 px-1 text-xs font-medium uppercase tracking-wider text-fg-muted">
                {{ t('nodeDetail.sectionNetwork') }}
              </h4>
              <div class="modal-section-card rounded-md overflow-hidden">
                <div class="modal-row-list">
                  <div
                    v-for="item in networkItems"
                    :key="item.key"
                    class="modal-row-hover flex items-start justify-between gap-3 px-3.5 py-2.5 text-xs transition-colors"
                  >
                    <span class="shrink-0 font-medium leading-5 text-fg-muted min-w-24 sm:min-w-35">
                      {{ item.label }}
                    </span>
                    <div class="flex min-w-0 flex-1 items-start justify-end gap-1.5">
                      <span
                        class="inline-flex items-center justify-end gap-1.5 break-all text-right font-mono leading-5 text-fg"
                      >
                        <CountryFlag v-if="item.flagCode" :code="item.flagCode" decorative size="xs" />
                        <span>{{ item.display }}</span>
                      </span>
                      <button
                        v-if="item.copyable"
                        :aria-label="t('actions.copy')"
                        :title="t('actions.copy')"
                        class="flex h-5 w-5 shrink-0 items-center justify-center rounded-sm text-fg-subtle transition-colors hover:bg-hover hover:text-fg"
                        type="button"
                        @click="copyText(item.display, item.key)"
                      >
                        <Check v-if="copiedKey === item.key" class="h-3.5 w-3.5 text-status-success" />
                        <Copy v-else class="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </section>

            <section v-for="section in detail.sections" :key="section.id">
              <h4 class="mb-1.5 px-1 text-xs font-medium uppercase tracking-wider text-fg-muted">
                {{ t(sectionTitleMap[section.id] || section.id) }}
              </h4>
              <div class="modal-section-card rounded-md overflow-hidden">
                <div class="modal-row-list">
                  <div
                    v-for="item in section.items"
                    :key="item.key"
                    class="modal-row-hover flex items-start justify-between gap-3 px-3.5 py-2.5 text-xs transition-colors"
                  >
                    <span class="shrink-0 font-medium leading-5 text-fg-muted min-w-24 sm:min-w-35">
                      {{ item.label }}
                    </span>
                    <div class="flex min-w-0 flex-1 items-start justify-end gap-1.5">
                      <span
                        v-if="item.kind === 'boolean'"
                        :class="
                          item.value
                            ? 'border-emerald-500/30 bg-emerald-500/10 text-status-success'
                            : 'border-line-strong bg-active text-fg-muted'
                        "
                        class="inline-flex items-center rounded-sm border px-1.5 py-0.5 font-mono text-xs"
                      >
                        {{ item.display }}
                      </span>
                      <span v-else class="break-all text-right font-mono leading-5 text-fg">
                        {{ item.display }}
                      </span>
                      <button
                        v-if="item.copyable"
                        :aria-label="t('actions.copy')"
                        :title="t('actions.copy')"
                        class="flex h-5 w-5 shrink-0 items-center justify-center rounded-sm text-fg-subtle transition-colors hover:bg-hover hover:text-fg"
                        type="button"
                        @click="copyText(item.display, item.key)"
                      >
                        <Check v-if="copiedKey === item.key" class="h-3.5 w-3.5 text-status-success" />
                        <Copy v-else class="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </section>

            <section v-if="detail.rawUrl">
              <h4 class="mb-1.5 px-1 text-xs font-medium uppercase tracking-wider text-fg-muted">
                {{ t('nodeDetail.rawUrl') }}
              </h4>
              <div class="modal-inset-surface rounded-md overflow-hidden">
                <ScrollArea class="max-h-28">
                  <pre
                    class="whitespace-pre-wrap break-all px-3.5 py-2.5 font-mono text-xs leading-relaxed text-fg-muted"
                    >{{ detail.rawUrl }}</pre
                  >
                </ScrollArea>
              </div>
            </section>
          </div>

          <div v-else-if="activeTab === 'yaml'">
            <div class="mb-1.5 flex items-center justify-between px-1">
              <h4 class="text-xs font-medium uppercase tracking-wider text-fg-muted">Clash Proxy YAML</h4>
              <button
                class="inline-flex items-center gap-1 rounded-sm px-2 py-0.5 text-xs font-medium text-fg-muted transition-colors hover:bg-hover hover:text-fg"
                type="button"
                @click="copyText(displayedYaml, '__yaml__')"
              >
                <Check v-if="copiedKey === '__yaml__'" class="h-3 w-3 text-status-success" />
                <Copy v-else class="h-3 w-3" />
                {{ t('nodeDetail.copyYaml') }}
              </button>
            </div>
            <div class="modal-inset-surface rounded-md overflow-hidden">
              <ScrollArea class="max-h-105" horizontal>
                <pre
                  class="px-3.5 py-3 font-mono text-xs leading-relaxed text-fg"
                  >{{ displayedYaml }}</pre
                >
              </ScrollArea>
            </div>
          </div>

          <div v-else-if="activeTab === 'json'">
            <div class="mb-1.5 flex items-center justify-between px-1">
              <h4 class="text-xs font-medium uppercase tracking-wider text-fg-muted">JSON</h4>
              <button
                class="inline-flex items-center gap-1 rounded-sm px-2 py-0.5 text-xs font-medium text-fg-muted transition-colors hover:bg-hover hover:text-fg"
                type="button"
                @click="copyText(detail.formattedJson, '__json__')"
              >
                <Check v-if="copiedKey === '__json__'" class="h-3 w-3 text-status-success" />
                <Copy v-else class="h-3 w-3" />
                {{ t('nodeDetail.copyJson') }}
              </button>
            </div>
            <div class="modal-inset-surface rounded-md overflow-hidden">
              <ScrollArea class="max-h-105" horizontal>
                <pre
                  class="px-3.5 py-3 font-mono text-xs leading-relaxed text-fg"
                  >{{ detail.formattedJson }}</pre
                >
              </ScrollArea>
            </div>
          </div>

          <div v-else-if="activeTab === 'qrcode'" class="flex flex-col items-center gap-4 py-4">
            <div class="rounded-md border border-line bg-white p-3">
              <canvas ref="qrCanvasRef" class="h-64 w-64 rounded-sm"></canvas>
            </div>
            <p class="max-w-xs text-center text-xs leading-relaxed text-fg-subtle">
              {{ t('qr.nodeScanHint') }}
            </p>
            <button
              class="inline-flex items-center gap-2 rounded-md bg-accent px-5 py-2 text-xs font-medium text-accent-fg transition-opacity hover:opacity-90"
              type="button"
              @click="downloadNodeQrCode"
            >
              <Download class="h-4 w-4" />
              {{ t('qr.saveImage') }}
            </button>
          </div>
        </div>
      </DialogBody>

      <DialogFooter v-if="detail.rawUrl">
        <Button
          class="w-full sm:w-auto"
          type="button"
          variant="primary"
          @click="copyText(detail.rawUrl, '__footer_url__')"
        >
          <Check v-if="copiedKey === '__footer_url__'" class="h-4 w-4 shrink-0 text-emerald-500" />
          <Copy v-else class="h-4 w-4 shrink-0" />
          <span>{{ t('actions.copyLink') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
