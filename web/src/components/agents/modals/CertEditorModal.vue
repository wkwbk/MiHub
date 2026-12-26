<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Cloud, Globe, KeyRound, Loader2, Server, ShieldCheck, Upload, Wifi, WifiOff } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { issueAgentCert, issueAgentWorkerCert, uploadAgentCert } from '@/lib/agent-api.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { pickLocalFile } from '@/utils/import-file.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import { formatPublicHost } from '../constants.js';
import { getDnsProviderCredentialHint, getDnsProviderTypeLabelKey } from '../domains-certs/types.js';
import type { CertKeyType, DnsProviderInfo, ManagedCertInfo, WorkerInfo } from '../types.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    mode?: 'auto' | 'custom';
    replaceDomain?: string;
    workers: WorkerInfo[];
    dnsProviders?: DnsProviderInfo[];
    hideIp?: boolean;
  }>(),
  {
    mode: 'auto',
    replaceDomain: '',
    dnsProviders: () => [],
    hideIp: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [cert?: ManagedCertInfo | null];
  'worker-issued': [];
  'manage-providers': [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const activeMode = ref<'auto' | 'custom'>('auto');
const challengeMethod = ref<'dns' | 'http'>('dns');
const selectedProviderId = ref('');
const domainsInput = ref('');
const httpDomain = ref('');
const httpWorkerId = ref('');
const email = ref('');
const keyType = ref<CertKeyType>('ecdsa256');
const customDomain = ref('');
const certPem = ref('');
const keyPem = ref('');
const pushMode = ref<'none' | 'all' | 'selected'>('none');
const selectedWorkerIds = ref<string[]>([]);
const autoRenew = ref(true);
const autoSyncNewWorkers = ref(false);
const submitting = ref(false);

const onlineWorkers = computed(() => props.workers.filter((w) => w.online));

const onlineWorkerOptions = computed(() =>
  onlineWorkers.value.map((wk) => ({
    value: wk.id,
    label: `${wk.name} (${formatPublicHost(wk.publicHost, props.hideIp)})`,
  })),
);

const hasConfiguredProvider = computed(() => props.dnsProviders.length > 0);
const isDnsBlocked = computed(
  () => activeMode.value === 'auto' && challengeMethod.value === 'dns' && !hasConfiguredProvider.value,
);
const showPushSelector = computed(
  () =>
    activeMode.value === 'custom' ||
    (activeMode.value === 'auto' && challengeMethod.value === 'dns' && hasConfiguredProvider.value),
);

const keyTypeOptions = computed<Array<{ value: CertKeyType; label: string }>>(() => [
  { value: 'ecdsa256', label: t('agents.modals.cloudflare.keyTypeEcdsa256') },
  { value: 'ecdsa384', label: t('agents.modals.cloudflare.keyTypeEcdsa384') },
  { value: 'rsa2048', label: t('agents.modals.cloudflare.keyTypeRsa2048') },
]);

const providerOptions = computed(() =>
  props.dnsProviders.map((p) => ({
    value: p.id,
    label: `${p.name} · ${t(getDnsProviderTypeLabelKey(p.type))}${
      p.isDefault ? ` (${t('agents.modals.cloudflare.providerDefaultBadge')})` : ''
    } · ${getDnsProviderCredentialHint(p)}`,
  })),
);

function syncDefaultProviderSelection() {
  if (props.dnsProviders.length === 0) {
    selectedProviderId.value = '';
    return;
  }
  if (selectedProviderId.value && props.dnsProviders.some((p) => p.id === selectedProviderId.value)) {
    return;
  }
  const def = props.dnsProviders.find((p) => p.isDefault) || props.dnsProviders[0];
  selectedProviderId.value = def.id;
}

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

function resetForm() {
  activeMode.value = props.replaceDomain ? 'custom' : props.mode;
  challengeMethod.value = 'dns';
  selectedProviderId.value = '';
  syncDefaultProviderSelection();
  domainsInput.value = '';
  httpDomain.value = '';
  httpWorkerId.value = onlineWorkers.value[0]?.id || props.workers[0]?.id || '';
  email.value = '';
  keyType.value = 'ecdsa256';
  customDomain.value = props.replaceDomain || '';
  certPem.value = '';
  keyPem.value = '';
  pushMode.value = 'none';
  autoRenew.value = true;
  autoSyncNewWorkers.value = false;
  selectedWorkerIds.value = onlineWorkers.value.map((w) => w.id);
}

watch(
  () => props.dnsProviders,
  () => {
    syncDefaultProviderSelection();
  },
  { deep: true },
);

watch(
  () => props.show,
  (open) => {
    if (open) {
      resetForm();
    }
  },
  { immediate: true },
);

function toggleWorkerSelection(workerId: string) {
  if (selectedWorkerIds.value.includes(workerId)) {
    selectedWorkerIds.value = selectedWorkerIds.value.filter((id) => id !== workerId);
  } else {
    selectedWorkerIds.value = [...selectedWorkerIds.value, workerId];
  }
}

async function handlePickPemFile(kind: 'cert' | 'key') {
  const accept = kind === 'cert' ? '.pem,.crt,.cer,.txt' : '.key,.pem,.txt';
  const [file] = await pickLocalFile({ accept, multiple: false });
  if (!file) return;
  const content = await file.text();
  if (kind === 'cert') {
    certPem.value = content.trim();
  } else {
    keyPem.value = content.trim();
  }
}

function buildPushPayload(): { pushAll?: boolean; targetWorkerIds?: string[] } {
  if (pushMode.value === 'all') {
    return { pushAll: true };
  }
  if (pushMode.value === 'selected' && selectedWorkerIds.value.length > 0) {
    return { targetWorkerIds: [...selectedWorkerIds.value] };
  }
  return {};
}

async function submitAutoDns() {
  const parsedDomains = domainsInput.value
    .split(/[\s,;]+/)
    .map((item) => item.trim().toLowerCase())
    .filter(Boolean);
  if (parsedDomains.length === 0) {
    emit('flash', t('agents.modals.cloudflare.certDomainRequired'), true);
    return;
  }
  submitting.value = true;
  try {
    const res = await issueAgentCert<{
      success: boolean;
      cert?: ManagedCertInfo;
      pushError?: string;
      error?: string;
    }>({
      domain: parsedDomains[0],
      domains: parsedDomains,
      ...(selectedProviderId.value ? { dnsProviderId: selectedProviderId.value } : {}),
      keyType: keyType.value,
      email: email.value.trim() || undefined,
      autoRenew: autoRenew.value,
      ...(autoSyncNewWorkers.value ? { autoSyncNewWorkers: true } : {}),
      ...buildPushPayload(),
    });
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.certIssueFailed'), true);
      return;
    }
    if (res.pushError) {
      emit('flash', t('agents.modals.cloudflare.pushPartialWarn', { error: res.pushError }), true);
    } else {
      emit('flash', t('agents.modals.cloudflare.certIssueSuccess', { domain: res.cert?.domain || parsedDomains[0] }));
    }
    emit('saved', res.cert || null);
    emit('update:show', false);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    submitting.value = false;
  }
}

async function submitAutoHttp() {
  const domain = httpDomain.value.trim().toLowerCase();
  if (!domain) {
    emit('flash', t('agents.modals.cloudflare.certDomainRequired'), true);
    return;
  }
  if (domain.startsWith('*.')) {
    emit('flash', t('agents.modals.cloudflare.httpWildcardError'), true);
    return;
  }
  if (!httpWorkerId.value) {
    emit('flash', t('agents.modals.cloudflare.httpNoOnlineWorkers'), true);
    return;
  }
  submitting.value = true;
  try {
    const res = await issueAgentWorkerCert<{ success: boolean; error?: string }>(httpWorkerId.value, {
      domain,
      keyType: keyType.value,
      email: email.value.trim() || undefined,
    });
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.httpIssueFailed'), true);
      return;
    }
    emit(
      'flash',
      t('agents.modals.cloudflare.httpIssueQueued', {
        worker: workerNameById(httpWorkerId.value),
        domain,
      }),
    );
    emit('worker-issued');
    emit('update:show', false);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    submitting.value = false;
  }
}

async function submitCustom() {
  if (!certPem.value.trim() || !keyPem.value.trim()) {
    emit('flash', t('agents.modals.cloudflare.customPemRequired'), true);
    return;
  }
  submitting.value = true;
  try {
    const domain = customDomain.value.trim().toLowerCase();
    const res = await uploadAgentCert<{
      success: boolean;
      cert?: ManagedCertInfo;
      pushError?: string;
      error?: string;
    }>({
      ...(domain ? { domain } : {}),
      certPem: certPem.value.trim(),
      keyPem: keyPem.value.trim(),
      ...(autoSyncNewWorkers.value ? { autoSyncNewWorkers: true } : {}),
      ...buildPushPayload(),
    });
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.uploadFailed'), true);
      return;
    }
    if (res.pushError) {
      emit('flash', t('agents.modals.cloudflare.pushPartialWarn', { error: res.pushError }), true);
    } else {
      emit('flash', t('agents.modals.cloudflare.uploadSuccess', { domain: res.cert?.domain || domain || 'TLS' }));
    }
    emit('saved', res.cert || null);
    emit('update:show', false);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    submitting.value = false;
  }
}

function handleSubmit() {
  if (activeMode.value === 'custom') {
    void submitCustom();
    return;
  }
  if (challengeMethod.value === 'http') {
    void submitAutoHttp();
    return;
  }
  void submitAutoDns();
}

const submitDisabled = computed(() => {
  if (submitting.value) return true;
  if (activeMode.value === 'custom') {
    return !certPem.value.trim() || !keyPem.value.trim();
  }
  if (challengeMethod.value === 'dns') {
    return !hasConfiguredProvider.value || !domainsInput.value.trim();
  }
  return !httpDomain.value.trim() || !httpWorkerId.value;
});
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="lg">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2 min-w-0">
            <ShieldCheck class="h-4 w-4 text-fg shrink-0" />
            <DialogTitle class="truncate">
              {{
                replaceDomain
                  ? t('agents.modals.cloudflare.replaceCertTitle', { domain: replaceDomain })
                  : t('agents.modals.cloudflare.editCertTitle')
              }}
            </DialogTitle>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <!-- Mode Switcher (Hidden when replacing an existing custom cert) -->
      <DialogSubheader v-if="!replaceDomain">
        <Tabs
          :model-value="activeMode"
          class="w-full"
          @update:model-value="(val) => (activeMode = String(val) as 'auto' | 'custom')"
        >
          <TabsList class="flex w-full" data-testid="cert-editor-modes" variant="modal">
            <TabsTrigger value="auto" variant="modal">
              <ShieldCheck class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.modals.cloudflare.modeAuto') }}
            </TabsTrigger>
            <TabsTrigger value="custom" variant="modal">
              <Upload class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.modals.cloudflare.modeCustom') }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </DialogSubheader>

      <DialogBody flush>
        <div class="bezel-sections text-xs">
          <!-- MODE A: Auto Issue via Let's Encrypt -->
          <div v-if="activeMode === 'auto'" class="space-y-3.5">
            <!-- Verification Method Selector -->
            <div class="flex flex-col gap-1.5">
              <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.verifyMethodLabel') }}</span>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5" data-testid="cert-challenge-methods">
                <button
                  :class="
                    challengeMethod === 'dns'
                      ? 'border-line-strong bg-active text-fg'
                      : 'border-line bg-inset/50 text-fg-muted hover:text-fg hover:border-line-strong'
                  "
                  class="rounded-md border p-2.5 text-left space-y-1 transition-colors cursor-pointer"
                  type="button"
                  @click="challengeMethod = 'dns'"
                >
                  <div class="flex items-center gap-1.5 font-semibold text-xs">
                    <Cloud class="h-3.5 w-3.5 shrink-0" />
                    {{ t('agents.modals.cloudflare.methodDns') }}
                  </div>
                  <p class="text-[11px] text-fg-muted leading-snug">
                    {{ t('agents.modals.cloudflare.methodDnsHint') }}
                  </p>
                </button>

                <button
                  :class="
                    challengeMethod === 'http'
                      ? 'border-line-strong bg-active text-fg'
                      : 'border-line bg-inset/50 text-fg-muted hover:text-fg hover:border-line-strong'
                  "
                  class="rounded-md border p-2.5 text-left space-y-1 transition-colors cursor-pointer"
                  type="button"
                  @click="challengeMethod = 'http'"
                >
                  <div class="flex items-center gap-1.5 font-semibold text-xs">
                    <Server class="h-3.5 w-3.5 shrink-0" />
                    {{ t('agents.modals.cloudflare.methodHttp') }}
                  </div>
                  <p class="text-[11px] text-fg-muted leading-snug">
                    {{ t('agents.modals.cloudflare.methodHttpHint') }}
                  </p>
                </button>
              </div>
            </div>

            <!-- DNS Unconfigured Guidance Card -->
            <div v-if="isDnsBlocked" class="callout-warning space-y-3 p-3.5" data-testid="cert-dns-unconfigured-card">
              <p class="leading-relaxed">{{ t('agents.modals.cloudflare.missingTokenCertHint') }}</p>
              <div class="flex flex-wrap items-center gap-2">
                <button
                  class="inline-flex h-8 px-3 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-surface text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
                  data-testid="cert-add-provider-btn"
                  type="button"
                  @click="emit('manage-providers')"
                >
                  <KeyRound class="h-3.5 w-3.5" />
                  {{ t('agents.modals.cloudflare.goToDnsSettingsBtn') }}
                </button>
                <button
                  class="inline-flex h-8 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-surface/70 text-xs font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  data-testid="cert-switch-http-btn"
                  type="button"
                  @click="challengeMethod = 'http'"
                >
                  {{ t('agents.modals.cloudflare.switchToHttpBtn') }}
                </button>
                <button
                  class="inline-flex h-8 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-surface/70 text-xs font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  data-testid="cert-switch-custom-btn"
                  type="button"
                  @click="activeMode = 'custom'"
                >
                  {{ t('agents.modals.cloudflare.switchToCustomBtn') }}
                </button>
              </div>
            </div>

            <template v-else>
              <!-- DNS Verification Inputs -->
              <template v-if="challengeMethod === 'dns'">
                <label class="flex flex-col gap-1.5">
                  <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.providerLabel') }}</span>
                  <Select
                    :model-value="selectedProviderId || undefined"
                    @update:model-value="(val) => (selectedProviderId = String(val ?? ''))"
                  >
                    <SelectTrigger data-testid="cert-provider-select" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="opt in providerOptions" :key="opt.value" :value="opt.value">
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </label>

                <label class="flex flex-col gap-1.5">
                  <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.certDomainsLabel') }}</span>
                  <Textarea
                    v-model="domainsInput"
                    :placeholder="t('agents.modals.cloudflare.certDomainsPlaceholder')"
                    class="min-h-16 resize-none text-xs font-mono"
                    data-testid="cert-dns-domains-input"
                  />
                </label>
              </template>

              <!-- HTTP Verification Inputs -->
              <template v-else>
                <label class="flex flex-col gap-1.5">
                  <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.httpTargetWorkerLabel') }}</span>
                  <div v-if="onlineWorkerOptions.length === 0" class="callout-warning">
                    {{ t('agents.modals.cloudflare.httpNoOnlineWorkers') }}
                  </div>
                  <Select
                    v-else
                    :model-value="httpWorkerId || undefined"
                    @update:model-value="(val) => (httpWorkerId = String(val ?? ''))"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="opt in onlineWorkerOptions" :key="opt.value" :value="opt.value">
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </label>

                <label class="flex flex-col gap-1.5">
                  <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.certDomainLabel') }}</span>
                  <input
                    v-model="httpDomain"
                    :placeholder="t('agents.modals.cloudflare.httpDomainPlaceholder')"
                    class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    data-testid="cert-http-domain-input"
                    type="text"
                  />
                </label>
              </template>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <label class="flex flex-col gap-1.5">
                  <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.keyTypeLabel') }}</span>
                  <Select :model-value="keyType" @update:model-value="(val) => (keyType = String(val) as CertKeyType)">
                    <SelectTrigger data-testid="cert-key-type-select" size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="opt in keyTypeOptions" :key="opt.value" :value="opt.value">
                        {{ opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </label>

                <label class="flex flex-col gap-1.5">
                  <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.issueEmailLabel') }}</span>
                  <input
                    v-model="email"
                    :placeholder="t('agents.modals.cloudflare.issueEmailPlaceholder')"
                    class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                    type="email"
                  />
                </label>
              </div>
            </template>
          </div>

          <!-- MODE B: Custom PEM Upload -->
          <div v-else class="space-y-3.5">
            <label class="flex flex-col gap-1.5">
              <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.customDomainLabel') }}</span>
              <input
                v-model="customDomain"
                :placeholder="t('agents.modals.cloudflare.customDomainPlaceholder')"
                :readonly="Boolean(replaceDomain)"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none read-only:opacity-70"
                data-testid="cert-custom-domain-input"
                type="text"
              />
            </label>

            <div class="space-y-1.5">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.certPemLabel') }}</span>
                <button
                  class="inline-flex h-6 px-2 items-center gap-1 rounded-sm border border-line bg-transparent text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  type="button"
                  @click="handlePickPemFile('cert')"
                >
                  <Upload class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.importFileBtn') }}
                </button>
              </div>
              <Textarea
                v-model="certPem"
                class="min-h-24 resize-none text-[11px] font-mono"
                data-testid="cert-custom-pem-input"
                placeholder="-----BEGIN CERTIFICATE-----"
              />
            </div>

            <div class="space-y-1.5">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.keyPemLabel') }}</span>
                <button
                  class="inline-flex h-6 px-2 items-center gap-1 rounded-sm border border-line bg-transparent text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  type="button"
                  @click="handlePickPemFile('key')"
                >
                  <Upload class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.importFileBtn') }}
                </button>
              </div>
              <Textarea
                v-model="keyPem"
                class="min-h-24 resize-none text-[11px] font-mono"
                data-testid="cert-custom-key-input"
                placeholder="-----BEGIN PRIVATE KEY-----"
              />
            </div>
          </div>

          <!-- Optional Auto-Push After Issue / Upload -->
          <div v-if="showPushSelector" class="space-y-2.5">
            <div v-if="workers.length > 0" class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-medium text-fg flex items-center gap-1.5">
                <Globe class="h-3.5 w-3.5 text-fg-muted" />
                {{ t('agents.modals.cloudflare.autoPushLabel') }}
              </span>
              <Tabs
                :model-value="pushMode"
                @update:model-value="(val) => (pushMode = String(val) as 'none' | 'all' | 'selected')"
              >
                <TabsList variant="modal">
                  <TabsTrigger class="h-6 px-2 text-[11px]" value="none" variant="modal">
                    {{ t('agents.modals.cloudflare.pushNone') }}
                  </TabsTrigger>
                  <TabsTrigger
                    :disabled="workers.length === 0"
                    class="h-6 px-2 text-[11px]"
                    value="all"
                    variant="modal"
                  >
                    {{ t('agents.modals.cloudflare.pushAllOption', { count: workers.length }) }}
                  </TabsTrigger>
                  <TabsTrigger class="h-6 px-2 text-[11px]" value="selected" variant="modal">
                    {{ t('agents.modals.cloudflare.pushSelectedOption') }}
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            </div>

            <div v-if="workers.length > 0 && pushMode === 'selected'" class="flex flex-wrap gap-2">
              <label
                v-for="wk in workers"
                :key="wk.id"
                class="inline-flex h-7 items-center gap-1.5 px-2.5 rounded-md border border-line bg-surface cursor-pointer select-none"
              >
                <Checkbox
                  :model-value="selectedWorkerIds.includes(wk.id)"
                  @update:model-value="toggleWorkerSelection(wk.id)"
                />
                <Wifi
                  v-if="wk.online"
                  :title="t('agents.telemetry.online')"
                  aria-hidden="true"
                  class="h-3.5 w-3.5 text-emerald-500 shrink-0"
                />
                <WifiOff
                  v-else
                  :title="t('agents.telemetry.offline')"
                  aria-hidden="true"
                  class="h-3.5 w-3.5 text-fg-muted shrink-0"
                />
                <CountryFlag :code="wk.region" size="xs" />
                <span :class="wk.online ? 'text-fg' : 'text-fg-muted'">{{ wk.name }}</span>
              </label>
            </div>

            <div :class="workers.length > 0 ? 'pt-2 border-t border-line-subtle' : ''" class="space-y-2">
              <label
                v-if="activeMode === 'auto' && challengeMethod === 'dns'"
                class="flex items-center gap-2 text-xs text-fg-muted cursor-pointer select-none"
              >
                <Checkbox v-model="autoRenew" data-testid="cert-auto-renew-checkbox" />
                <span>{{ t('agents.modals.cloudflare.autoRenewCreateLabel') }}</span>
              </label>

              <label class="flex items-center gap-2 text-xs text-fg-muted cursor-pointer select-none">
                <Checkbox v-model="autoSyncNewWorkers" data-testid="cert-auto-sync-new-workers" />
                <span>{{ t('agents.modals.cloudflare.autoSyncNewWorkersLabel') }}</span>
              </label>
            </div>
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.cloudflare.cancel') }}
        </Button>
        <Button
          v-if="!isDnsBlocked"
          :disabled="submitDisabled"
          data-testid="cert-editor-submit"
          type="button"
          @click="handleSubmit"
        >
          <Loader2 v-if="submitting" class="h-3.5 w-3.5 animate-spin mr-1.5" />
          {{
            activeMode === 'custom'
              ? submitting
                ? t('agents.modals.cloudflare.uploadingCert')
                : t('agents.modals.cloudflare.uploadCertBtn')
              : submitting
                ? t('agents.modals.cloudflare.issuingCert')
                : t('agents.modals.cloudflare.issueCertBtn')
          }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
