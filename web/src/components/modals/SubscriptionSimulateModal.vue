<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { AlertTriangle, Check, CheckCircle2, Copy, Loader2, Play, ShieldAlert } from '@lucide/vue';
import type { ProfileConfig } from '@/core/types.js';
import { fetchMembers, type GlobalMemberItem } from '@/lib/api/members.js';
import { simulateSubscription, type SubscriptionSimulateResponse } from '@/lib/api/resources.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { useI18n } from '@/i18n/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogHeader,
  DialogSection,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';

const props = defineProps<{
  show: boolean;
  profile: ProfileConfig | null;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

const { t } = useI18n();

const UA_PRESETS = [
  { id: 'clash-verge', label: 'Clash Verge Rev', ua: 'clash-verge/v2.2.3' },
  { id: 'mihomo-party', label: 'Mihomo Party', ua: 'mihomo.party/v1.5.10' },
  { id: 'flclash', label: 'FlClash', ua: 'FlClash/v0.8.80' },
  { id: 'openclash', label: 'OpenClash (Router)', ua: 'OpenClash/0.46.0' },
  { id: 'singbox-112', label: 'sing-box 1.12 (SFA)', ua: 'SFA/1.12.0 (sing-box 1.12.0)' },
  { id: 'hiddify', label: 'HiddifyNext', ua: 'HiddifyNext/2.5.7' },
  { id: 'shadowrocket', label: 'Shadowrocket', ua: 'Shadowrocket/2100 CFNetwork' },
  { id: 'surge-5', label: 'Surge 5', ua: 'Surge/5.0.0' },
  { id: 'loon', label: 'Loon', ua: 'Loon/3.2.0' },
  { id: 'quanx', label: 'Quantumult X', ua: 'Quantumult%20X/1.4.2' },
  { id: 'v2rayng', label: 'v2rayNG', ua: 'v2rayNG/1.9.10' },
  { id: 'happ', label: 'Happ', ua: 'Happ/2.4.0' },
  {
    id: 'safari',
    label: 'Safari Browser (Portal)',
    ua: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Safari/605.1.15',
  },
  { id: 'custom', label: 'Custom User-Agent', ua: '' },
] as const;

const TARGET_OVERRIDES = [
  { value: '', labelKey: 'simulateModal.targetAuto' },
  { value: 'clash', label: 'Clash / Mihomo' },
  { value: 'singbox', label: 'sing-box' },
  { value: 'surge', label: 'Surge' },
  { value: 'loon', label: 'Loon' },
  { value: 'quanx', label: 'Quantumult X' },
  { value: 'base64', label: 'Base64 / V2Ray' },
  { value: 'nodes', label: 'Raw Node URIs' },
];

const selectedPreset = ref<string>('clash-verge');
const customUa = ref<string>('clash-verge/v2.2.3');
const explicitTarget = ref<string>('');
const selectedMemberId = ref<string>('');
const availableMembers = ref<GlobalMemberItem[]>([]);
const selectedMemberSelectValue = computed({
  get: () => selectedMemberId.value || '__anonymous__',
  set: (value: string) => {
    selectedMemberId.value = value === '__anonymous__' ? '' : value;
    void runSimulation();
  },
});
const explicitTargetSelectValue = computed({
  get: () => explicitTarget.value || '__auto__',
  set: (value: string) => {
    explicitTarget.value = value === '__auto__' ? '' : value;
    void runSimulation();
  },
});
const loading = ref(false);
const errorMsg = ref('');
const result = ref<SubscriptionSimulateResponse | null>(null);
const previewCopied = ref(false);

const headerEntries = computed(() => {
  if (!result.value?.headers) return [];
  return Object.entries(result.value.headers).sort(([a], [b]) => a.localeCompare(b));
});

const compatRatioText = computed(() => {
  const c = result.value?.compatibility;
  if (!c) return '';
  return `${c.supportedNodes} / ${c.totalNodes}`;
});

function handlePresetChange(presetId: string): void {
  selectedPreset.value = presetId;
  const found = UA_PRESETS.find((p) => p.id === presetId);
  if (found && found.id !== 'custom') {
    customUa.value = found.ua;
    void runSimulation();
  }
}

async function loadMembersSafely(): Promise<void> {
  try {
    availableMembers.value = await fetchMembers();
  } catch {
    availableMembers.value = [];
  }
}

async function runSimulation(): Promise<void> {
  if (!props.show) return;
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await simulateSubscription({
      ...(props.profile?.id ? { profileId: props.profile.id } : {}),
      ...(selectedMemberId.value ? { memberId: selectedMemberId.value } : {}),
      userAgent: customUa.value.trim(),
      ...(explicitTarget.value ? { target: explicitTarget.value } : {}),
      ...(selectedPreset.value === 'safari' ? { accept: 'text/html' } : {}),
    });
    result.value = res;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : t('simulateModal.runFailed');
    result.value = null;
  } finally {
    loading.value = false;
  }
}

async function copyPreview(): Promise<void> {
  if (!result.value?.preview) return;
  previewCopied.value = await copyTextToClipboard(result.value.preview);
}

watch(
  () => [props.show, props.profile?.id] as const,
  ([open]) => {
    if (open) {
      previewCopied.value = false;
      void loadMembersSafely();
      void runSimulation();
    }
  },
  { immediate: true },
);
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="4xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <DialogTitle>
              {{ t('simulateModal.title', { name: profile?.name || 'Default' }) }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              {{ t('simulateModal.subtitle') }}
            </p>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody flush>
        <div class="bezel-sections text-xs">
          <div>
            <div class="grid grid-cols-1 md:grid-cols-12 gap-2.5 items-end">
              <div class="md:col-span-3 flex flex-col gap-1.5">
                <span class="text-fg-muted font-medium">{{ t('simulateModal.presetLabel') }}</span>
                <Select
                  :model-value="selectedPreset"
                  @update:model-value="handlePresetChange(String($event ?? 'clash-verge'))"
                >
                  <SelectTrigger data-testid="simulate-ua-preset" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="p in UA_PRESETS" :key="p.id" :value="p.id">{{ p.label }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <label class="md:col-span-4 flex flex-col gap-1.5">
                <span class="text-fg-muted font-medium">User-Agent</span>
                <input
                  v-model="customUa"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset font-mono text-xs text-fg focus:border-line-strong focus:outline-none"
                  data-testid="simulate-ua-input"
                  placeholder="clash-verge/v2.2.3"
                  type="text"
                  @input="selectedPreset = 'custom'"
                />
              </label>

              <div class="md:col-span-2 flex flex-col gap-1.5">
                <span class="text-fg-muted font-medium">模拟用户</span>
                <Select v-model="selectedMemberSelectValue">
                  <SelectTrigger data-testid="simulate-member-select" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="__anonymous__">不指定用户（仅裸链）</SelectItem>
                    <SelectItem v-for="item in availableMembers" :key="item.member.id" :value="item.member.id">
                      {{ item.member.email || item.member.id }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div class="md:col-span-2 flex flex-col gap-1.5">
                <span class="text-fg-muted font-medium">{{ t('simulateModal.targetOverrideLabel') }}</span>
                <Select v-model="explicitTargetSelectValue">
                  <SelectTrigger data-testid="simulate-target-select" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem
                      v-for="opt in TARGET_OVERRIDES"
                      :key="opt.value || '__auto__'"
                      :value="opt.value || '__auto__'"
                    >
                      {{ opt.labelKey ? t(opt.labelKey) : opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div class="md:col-span-1">
                <Button
                  size="sm"
                  :disabled="loading"
                  class="w-full"
                  data-testid="simulate-run-btn"
                  type="button"
                  @click="runSimulation"
                >
                  <Loader2 v-if="loading" class="h-3.5 w-3.5 animate-spin" />
                  <Play v-else class="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>
          </div>

          <div v-if="errorMsg">
            <div class="callout-danger" data-testid="simulate-error">
              {{ errorMsg }}
            </div>
          </div>

          <template v-else-if="result">
            <div class="space-y-3">
              <div class="flex flex-wrap items-center gap-2">
                <span
                  class="px-2 py-0.5 rounded-sm border border-line-strong bg-active font-mono font-semibold text-fg"
                >
                  target={{ result.detectedTarget }}
                </span>
                <span
                  v-if="result.resolvedIdentity"
                  class="px-2 py-0.5 rounded-sm border border-indigo-500/30 bg-indigo-500/10 text-indigo-600 dark:text-indigo-400 font-medium"
                  data-testid="simulate-resolved-identity"
                >
                  <template v-if="result.resolvedIdentity.anonymous || !result.resolvedIdentity.memberId">
                    订阅组裸链（未指定用户）
                  </template>
                  <template v-else> 用户: {{ result.resolvedIdentity.displayName }} </template>
                </span>
                <span
                  :class="
                    result.isMetaCore
                      ? 'border-status-success-border bg-status-success-bg text-status-success'
                      : 'border-line bg-inset text-fg-muted'
                  "
                  class="px-2 py-0.5 rounded-sm border font-mono"
                >
                  {{ result.isMetaCore ? 'Clash.Meta / Mihomo' : 'Legacy / Non-Meta' }}
                </span>
                <span
                  v-if="result.singboxVersion"
                  class="px-2 py-0.5 rounded-sm border border-line bg-inset font-mono text-fg"
                >
                  sing-box {{ result.singboxVersion.Major }}.{{ result.singboxVersion.Minor }}
                </span>
                <span
                  v-if="result.isPortalCandidate"
                  class="px-2 py-0.5 rounded-sm border border-sky-500/35 bg-sky-500/10 text-sky-500 font-medium"
                >
                  {{ t('simulateModal.browserPortalFlag') }}
                </span>
                <Badge
                  v-if="result.compatibility"
                  :variant="result.compatibility.droppedNodes > 0 ? 'warning' : 'success'"
                  class="px-2"
                  data-testid="simulate-compat-summary"
                  size="sm"
                >
                  <AlertTriangle v-if="result.compatibility.droppedNodes > 0" class="h-3 w-3" />
                  <CheckCircle2 v-else class="h-3 w-3" />
                  <span>{{ t('simulateModal.compatSummaryLabel', { ratio: compatRatioText }) }}</span>
                </Badge>
                <Badge
                  v-if="(result.proxyProviderCount || 0) > 0"
                  class="px-2"
                  data-testid="simulate-proxy-provider-badge"
                  size="sm"
                  variant="info"
                >
                  {{ t('simulateModal.clashProxyProviderCount', { count: result.proxyProviderCount }) }}
                </Badge>
              </div>

              <div
                v-if="(result.skippedAuthSelfHostedCount || 0) > 0"
                class="flex items-start gap-2 rounded-md border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300"
                data-testid="simulate-skipped-self-hosted-notice"
              >
                <AlertTriangle class="h-4 w-4 shrink-0 mt-0.5 text-amber-500" />
                <span>
                  未选择用户，已跳过
                  {{ result.skippedAuthSelfHostedCount }} 个需要认证的自建节点（仅输出机场订阅、独立节点及无认证协议）。
                </span>
              </div>

              <div
                v-if="result.sharePolicy && !result.sharePolicy.allowed"
                class="callout-danger flex items-center gap-2"
                data-testid="simulate-share-blocked"
              >
                <ShieldAlert class="h-4 w-4 shrink-0" />
                <span>{{
                  t('simulateModal.shareBlockedLabel', { reason: result.sharePolicy.reason || 'denied' })
                }}</span>
              </div>

              <div
                v-if="
                  (result.compatibility?.warnings?.length || 0) > 0 || (result.compatibility?.dropped?.length || 0) > 0
                "
                class="rounded-md border border-status-warning-border bg-status-warning-bg/40 p-3 space-y-2"
                data-testid="simulate-dropped-list"
              >
                <div v-for="w in result.compatibility.warnings || []" :key="w" class="font-medium text-status-warning">
                  {{ w }}
                </div>
                <div
                  v-if="(result.compatibility.dropped?.length || 0) > 0"
                  class="grid grid-cols-1 sm:grid-cols-2 gap-1.5 text-[11px]"
                >
                  <div
                    v-for="(item, idx) in result.compatibility.dropped"
                    :key="`${item.name}-${idx}`"
                    class="rounded-md border border-line bg-surface px-2 py-1 flex items-center justify-between gap-2"
                  >
                    <span class="truncate font-mono text-fg">{{ item.name }}</span>
                    <span class="shrink-0 text-fg-muted">{{ item.protocol }} · {{ item.reason }}</span>
                  </div>
                </div>
              </div>
            </div>

            <DialogSection :title="t('simulateModal.headersTitle')" data-testid="simulate-headers">
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-1.5 font-mono text-[11px]">
                <div v-for="[hk, hv] in headerEntries" :key="hk" class="truncate text-fg-muted">
                  <span class="text-fg font-semibold">{{ hk }}:</span> {{ hv }}
                </div>
              </div>
            </DialogSection>

            <DialogSection flush>
              <template #title>
                <span class="text-xs font-semibold text-fg">
                  {{ t('simulateModal.previewTitle', { bytes: result.totalBytes }) }}
                  <span v-if="result.truncated" class="font-normal text-fg-subtle"
                    >({{ t('simulateModal.truncatedNote') }})</span
                  >
                </span>
              </template>
              <template #actions>
                <button
                  class="inline-flex h-7 items-center gap-1 rounded-md border border-line bg-transparent px-2.5 text-xs text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
                  type="button"
                  @click="copyPreview"
                >
                  <Check v-if="previewCopied" class="h-3 w-3 text-emerald-500" />
                  <Copy v-else class="h-3 w-3" />
                  <span>{{ previewCopied ? t('actions.copy') : t('actions.copy') }}</span>
                </button>
              </template>
              <ScrollArea class="max-h-72">
                <pre
                  class="px-3.5 py-3 sm:px-4 font-mono text-[11px] leading-relaxed text-fg whitespace-pre-wrap break-all"
                  data-testid="simulate-preview-code"
                  >{{ result.preview }}</pre>
              </ScrollArea>
            </DialogSection>
          </template>
        </div>
      </DialogBody>
    </DialogContent>
  </Dialog>
</template>
