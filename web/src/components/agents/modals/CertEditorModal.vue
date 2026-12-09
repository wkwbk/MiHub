<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Cloud, Globe, KeyRound, Loader2, Server, ShieldCheck, Upload } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { issueAgentCert, issueWorkerCert, uploadAgentCert } from '@/lib/agent-api.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { formatPublicHost } from '../constants.js';
import type { DnsProviderInfo, ManagedCertInfo, WorkerInfo } from '../types.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    mode?: 'auto' | 'custom';
    replaceDomain?: string;
    workers: WorkerInfo[];
    dnsProviders?: DnsProviderInfo[];
    hasCfToken?: boolean;
    hideIp?: boolean;
  }>(),
  {
    mode: 'auto',
    replaceDomain: '',
    dnsProviders: () => [],
    hasCfToken: false,
    hideIp: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [cert?: ManagedCertInfo | null];
  'worker-issued': [];
  'manage-providers': [];
  'go-settings': [];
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
const customDomain = ref('');
const certPem = ref('');
const keyPem = ref('');
const pushMode = ref<'none' | 'all' | 'selected'>('none');
const selectedWorkerIds = ref<string[]>([]);
const submitting = ref(false);

const certFileInput = ref<HTMLInputElement | null>(null);
const keyFileInput = ref<HTMLInputElement | null>(null);

const onlineWorkers = computed(() => props.workers.filter((w) => w.online));

const onlineWorkerOptions = computed(() =>
  onlineWorkers.value.map((wk) => ({
    value: wk.id,
    label: `${wk.name} (${formatPublicHost(wk.publicHost, props.hideIp)})`,
  })),
);

const showPushSelector = computed(() => activeMode.value === 'custom' || challengeMethod.value === 'dns');

const hasConfiguredProvider = computed(() => props.dnsProviders.length > 0 || Boolean(props.hasCfToken));

const providerOptions = computed(() =>
  props.dnsProviders.map((p) => ({
    value: p.id,
    label: `${p.name}${p.isDefault ? ` (${t('agents.modals.cloudflare.providerDefaultBadge')})` : ''}${
      p.tokenHint ? ` · ${p.tokenHint}` : ''
    }`,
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
  customDomain.value = props.replaceDomain || '';
  certPem.value = '';
  keyPem.value = '';
  pushMode.value = 'none';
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

async function handlePemFileChange(kind: 'cert' | 'key', evt: Event) {
  const input = evt.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (!file) return;
  try {
    const content = await file.text();
    if (kind === 'cert') {
      certPem.value = content.trim();
    } else {
      keyPem.value = content.trim();
    }
  } finally {
    if (input) input.value = '';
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
      email: email.value.trim() || undefined,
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
    const res = await issueWorkerCert<{ success: boolean; error?: string }>(httpWorkerId.value, {
      domain,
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
        <div class="flex items-center gap-2">
          <ShieldCheck class="h-4 w-4 text-fg" />
          <DialogTitle>
            {{
              replaceDomain
                ? t('agents.modals.cloudflare.replaceCertTitle', { domain: replaceDomain })
                : t('agents.modals.cloudflare.editCertTitle')
            }}
          </DialogTitle>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <!-- Mode Switcher (Hidden when replacing an existing custom cert) -->
          <div
            v-if="!replaceDomain"
            class="flex w-full sm:inline-flex sm:w-auto items-center gap-1 rounded-md border border-line bg-inset p-0.5"
            data-testid="cert-editor-modes"
          >
            <button
              :class="
                activeMode === 'auto' ? 'bg-surface text-fg font-semibold shadow-xs' : 'text-fg-muted hover:text-fg'
              "
              class="inline-flex h-7 flex-1 sm:flex-none px-3 items-center justify-center gap-1.5 rounded-sm text-xs transition-colors cursor-pointer"
              type="button"
              @click="activeMode = 'auto'"
            >
              <ShieldCheck class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.modals.cloudflare.modeAuto') }}
            </button>
            <button
              :class="
                activeMode === 'custom' ? 'bg-surface text-fg font-semibold shadow-xs' : 'text-fg-muted hover:text-fg'
              "
              class="inline-flex h-7 flex-1 sm:flex-none px-3 items-center justify-center gap-1.5 rounded-sm text-xs transition-colors cursor-pointer"
              type="button"
              @click="activeMode = 'custom'"
            >
              <Upload class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.modals.cloudflare.modeCustom') }}
            </button>
          </div>

          <!-- MODE A: Auto Issue via Let's Encrypt -->
          <div v-if="activeMode === 'auto'" class="space-y-3.5">
            <p class="text-[11px] text-fg-muted">
              {{ t('agents.modals.cloudflare.autoIssueSubtitle') }}
            </p>

            <!-- Verification Method Selector -->
            <div class="space-y-1.5">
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

            <!-- DNS Verification Inputs -->
            <template v-if="challengeMethod === 'dns'">
              <div
                v-if="!hasConfiguredProvider"
                class="callout-warning flex flex-wrap items-center justify-between gap-2"
              >
                <span>{{ t('agents.modals.cloudflare.missingTokenCertHint') }}</span>
                <div class="flex flex-wrap items-center gap-1.5">
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-surface text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
                    data-testid="cert-add-provider-btn"
                    type="button"
                    @click="emit('manage-providers')"
                  >
                    <KeyRound class="h-3 w-3" />
                    {{ t('agents.modals.cloudflare.addProviderBtn') }}
                  </button>
                  <button
                    class="inline-flex h-7 px-2.5 items-center justify-center whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click="
                      emit('update:show', false);
                      emit('go-settings');
                    "
                  >
                    {{ t('agents.modals.cloudflare.goSettingsLink') }}
                  </button>
                </div>
              </div>

              <div v-if="dnsProviders.length > 0" class="space-y-1.5">
                <div class="flex items-center justify-between gap-2">
                  <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.providerLabel') }}</span>
                  <button
                    class="inline-flex h-6 px-2 items-center gap-1 rounded border border-line bg-transparent text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                    data-testid="cert-manage-providers-btn"
                    type="button"
                    @click="emit('manage-providers')"
                  >
                    <KeyRound class="h-3 w-3" />
                    {{ t('agents.modals.cloudflare.manageProvidersBtn') }}
                  </button>
                </div>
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
              </div>

              <label class="block space-y-1.5">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.certDomainsLabel') }}</span>
                <textarea
                  v-model="domainsInput"
                  :placeholder="t('agents.modals.cloudflare.certDomainsPlaceholder')"
                  class="w-full min-h-16 px-3 py-2 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  data-testid="cert-dns-domains-input"
                />
              </label>

              <label class="block space-y-1.5">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.issueEmailPlaceholder') }}</span>
                <input
                  v-model="email"
                  :placeholder="t('agents.modals.cloudflare.issueEmailPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="email"
                />
              </label>
            </template>

            <!-- HTTP Verification Inputs -->
            <template v-else>
              <label class="block space-y-1.5">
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

              <label class="block space-y-1.5">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.certDomainLabel') }}</span>
                <input
                  v-model="httpDomain"
                  :placeholder="t('agents.modals.cloudflare.httpDomainPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  data-testid="cert-http-domain-input"
                  type="text"
                />
              </label>

              <label class="block space-y-1.5">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.issueEmailPlaceholder') }}</span>
                <input
                  v-model="email"
                  :placeholder="t('agents.modals.cloudflare.issueEmailPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="email"
                />
              </label>
            </template>
          </div>

          <!-- MODE B: Custom PEM Upload -->
          <div v-else class="space-y-3.5">
            <label class="block space-y-1.5">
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
                <input
                  ref="certFileInput"
                  accept=".pem,.crt,.cer,.txt"
                  class="hidden"
                  type="file"
                  @change="handlePemFileChange('cert', $event)"
                />
                <button
                  class="inline-flex h-6 px-2 items-center gap-1 rounded border border-line bg-transparent text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  type="button"
                  @click="certFileInput?.click()"
                >
                  <Upload class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.importFileBtn') }}
                </button>
              </div>
              <textarea
                v-model="certPem"
                class="w-full min-h-24 px-3 py-2 rounded-md border border-line bg-inset text-[11px] text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                data-testid="cert-custom-pem-input"
                placeholder="-----BEGIN CERTIFICATE-----"
              />
            </div>

            <div class="space-y-1.5">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.keyPemLabel') }}</span>
                <input
                  ref="keyFileInput"
                  accept=".key,.pem,.txt"
                  class="hidden"
                  type="file"
                  @change="handlePemFileChange('key', $event)"
                />
                <button
                  class="inline-flex h-6 px-2 items-center gap-1 rounded border border-line bg-transparent text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                  type="button"
                  @click="keyFileInput?.click()"
                >
                  <Upload class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.importFileBtn') }}
                </button>
              </div>
              <textarea
                v-model="keyPem"
                class="w-full min-h-24 px-3 py-2 rounded-md border border-line bg-inset text-[11px] text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                data-testid="cert-custom-key-input"
                placeholder="-----BEGIN PRIVATE KEY-----"
              />
            </div>
          </div>

          <!-- Optional Auto-Push After Issue / Upload -->
          <div v-if="showPushSelector && workers.length > 0" class="modal-section-card rounded-md p-3 space-y-2.5">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-medium text-fg flex items-center gap-1.5">
                <Globe class="h-3.5 w-3.5 text-fg-muted" />
                {{ t('agents.modals.cloudflare.autoPushLabel') }}
              </span>
              <div class="inline-flex items-center gap-1 rounded-md border border-line bg-inset p-0.5">
                <button
                  :class="
                    pushMode === 'none' ? 'bg-surface text-fg font-semibold shadow-xs' : 'text-fg-muted hover:text-fg'
                  "
                  class="h-6 px-2 rounded-sm text-[11px] transition-colors cursor-pointer"
                  type="button"
                  @click="pushMode = 'none'"
                >
                  {{ t('agents.modals.cloudflare.pushNone') }}
                </button>
                <button
                  :class="
                    pushMode === 'all' ? 'bg-surface text-fg font-semibold shadow-xs' : 'text-fg-muted hover:text-fg'
                  "
                  :disabled="onlineWorkers.length === 0"
                  class="h-6 px-2 rounded-sm text-[11px] transition-colors disabled:opacity-50 cursor-pointer"
                  type="button"
                  @click="pushMode = 'all'"
                >
                  {{ t('agents.modals.cloudflare.pushAllOption', { count: onlineWorkers.length }) }}
                </button>
                <button
                  :class="
                    pushMode === 'selected'
                      ? 'bg-surface text-fg font-semibold shadow-xs'
                      : 'text-fg-muted hover:text-fg'
                  "
                  class="h-6 px-2 rounded-sm text-[11px] transition-colors cursor-pointer"
                  type="button"
                  @click="pushMode = 'selected'"
                >
                  {{ t('agents.modals.cloudflare.pushSelectedOption') }}
                </button>
              </div>
            </div>

            <div v-if="pushMode === 'selected'" class="flex flex-wrap gap-2">
              <label
                v-for="wk in workers"
                :key="wk.id"
                class="inline-flex h-7 items-center gap-1.5 px-2.5 rounded-md border border-line bg-surface cursor-pointer select-none"
              >
                <Checkbox
                  :model-value="selectedWorkerIds.includes(wk.id)"
                  @update:model-value="toggleWorkerSelection(wk.id)"
                />
                <span class="text-fg">{{ wk.name }}</span>
                <span :class="wk.online ? 'text-status-success' : 'text-fg-muted'" class="text-[10px]">
                  ({{ wk.online ? t('agents.modals.cloudflare.online') : t('agents.modals.cloudflare.offline') }})
                </span>
              </label>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.cloudflare.cancel') }}
        </Button>
        <Button :disabled="submitDisabled" data-testid="cert-editor-submit" type="button" @click="handleSubmit">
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
