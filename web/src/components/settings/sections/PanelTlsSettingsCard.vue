<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { CheckCircle2, ExternalLink, Loader2, RefreshCw, RotateCw, ShieldCheck, ShieldOff } from '@lucide/vue';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { request } from '@/lib/http.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Button } from '@/components/ui/button/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { isDesktopApp } from '@/utils/desktop.js';

export interface PanelTLSCertInfo {
  subject: string;
  issuer: string;
  dnsNames?: string[];
  ipAddresses?: string[];
  notBefore: string;
  notAfter: string;
  daysLeft: number;
  fingerprintSha256: string;
}

export interface PanelManagedCertOption {
  domain: string;
  domains?: string[];
  issuer?: string;
  notAfter?: string;
  daysLeft: number;
  certFile: string;
  keyFile: string;
}

export interface PanelTLSStatus {
  enabled: boolean;
  active: boolean;
  source: string;
  managedByEnv: boolean;
  disabledByEnv: boolean;
  desktopMode: boolean;
  listenAddr: string;
  certFile: string;
  keyFile: string;
  activeCertFile?: string;
  activeKeyFile?: string;
  restartRequired: boolean;
  lastReloadAt?: string;
  lastError?: string;
  certInfo?: PanelTLSCertInfo | null;
}

const { showToast } = useToastStore();
const { t } = useI18n();

const loading = ref(true);
const testing = ref(false);
const saving = ref(false);
const reloading = ref(false);
const restarting = ref(false);
const restartModalOpen = ref(false);
const redirectUrl = ref('');

const status = ref<PanelTLSStatus>({
  enabled: false,
  active: false,
  source: 'none',
  managedByEnv: false,
  disabledByEnv: false,
  desktopMode: false,
  listenAddr: '',
  certFile: '',
  keyFile: '',
  restartRequired: false,
  certInfo: null,
});

const formEnabled = ref(false);
const formCertFile = ref('');
const formKeyFile = ref('');
const previewCertInfo = ref<PanelTLSCertInfo | null>(null);
const managedCerts = ref<PanelManagedCertOption[]>([]);
const selectedManagedCertDomain = ref('');

let redirectTimer: ReturnType<typeof setTimeout> | null = null;

function clearRedirectTimer(): void {
  if (redirectTimer !== null) {
    clearTimeout(redirectTimer);
    redirectTimer = null;
  }
}

const isDesktopRuntime = isDesktopApp();
const isLocked = computed(() => status.value.managedByEnv || status.value.disabledByEnv || status.value.desktopMode);
const hideCard = computed(() => isDesktopRuntime || (!loading.value && status.value.desktopMode));
const hasPendingToggleChange = computed(() => formEnabled.value !== status.value.enabled);
const showEditableForm = computed(() => !isLocked.value && formEnabled.value);
const hasBodyContent = computed(
  () =>
    !loading.value &&
    (status.value.disabledByEnv ||
      status.value.managedByEnv ||
      status.value.active ||
      status.value.restartRequired ||
      Boolean(status.value.lastError) ||
      Boolean(redirectUrl.value) ||
      formEnabled.value ||
      hasPendingToggleChange.value),
);

const displayedCertInfo = computed(() => previewCertInfo.value ?? status.value.certInfo ?? null);
const isPreviewInfo = computed(() => previewCertInfo.value !== null);

const displayedSans = computed(() => {
  const info = displayedCertInfo.value;
  if (!info) return '';
  return [...(info.dnsNames ?? []), ...(info.ipAddresses ?? [])].join(', ');
});

const targetRestartScheme = computed(() => {
  if (status.value.managedByEnv) return 'https';
  if (status.value.disabledByEnv) return 'http';
  return status.value.enabled ? 'https' : 'http';
});

const targetUrlPreview = computed(() => {
  if (typeof window === 'undefined' || !window.location?.host) {
    return '';
  }
  return `${targetRestartScheme.value}://${window.location.host}${window.location.pathname || ''}${window.location.search || ''}`;
});

function applyStatusPayload(next: Partial<PanelTLSStatus> | undefined | null): void {
  if (!next || typeof next !== 'object') return;
  status.value = {
    ...status.value,
    ...next,
    certInfo: next.certInfo ?? null,
  };
  formEnabled.value = Boolean(status.value.enabled);
  formCertFile.value = status.value.certFile || '';
  formKeyFile.value = status.value.keyFile || '';
}

const activeManagedCertDomain = computed(() => {
  const dom = selectedManagedCertDomain.value.trim();
  if (!dom) return '';
  const matched = managedCerts.value.find((c) => c.domain === dom);
  if (!matched) return '';
  if (formCertFile.value.trim() !== matched.certFile || formKeyFile.value.trim() !== matched.keyFile) {
    return '';
  }
  return dom;
});

const activeManagedCertSelectValue = computed({
  get: () => activeManagedCertDomain.value || '__manual__',
  set: (value: string) => {
    handleSelectManagedCert(value === '__manual__' ? '' : value);
  },
});

function handleSelectManagedCert(domain: string): void {
  selectedManagedCertDomain.value = domain;
  const matched = managedCerts.value.find((c) => c.domain === domain);
  if (!matched) return;
  formCertFile.value = matched.certFile;
  formKeyFile.value = matched.keyFile;
  if (!formEnabled.value) {
    formEnabled.value = true;
  }
}

async function loadStatus(): Promise<void> {
  if (isDesktopRuntime) {
    status.value.desktopMode = true;
    loading.value = false;
    return;
  }
  loading.value = true;
  try {
    const res = await request<{
      success?: boolean;
      tls?: PanelTLSStatus;
      managedCerts?: PanelManagedCertOption[];
    }>(API_ENDPOINTS.SYSTEM_TLS);
    if (res?.tls) {
      applyStatusPayload(res.tls);
    }
    managedCerts.value = Array.isArray(res?.managedCerts) ? res.managedCerts : [];
    const matched = managedCerts.value.find(
      (c) => c.certFile === formCertFile.value.trim() && c.keyFile === formKeyFile.value.trim(),
    );
    selectedManagedCertDomain.value = matched?.domain || '';
  } catch {
    // Non-fatal on initial load (e.g. partial mocks)
  } finally {
    loading.value = false;
  }
}

async function handleVerifyPaths(): Promise<void> {
  const certFile = formCertFile.value.trim();
  const keyFile = formKeyFile.value.trim();
  if (!certFile || !keyFile) {
    showToast(t('systemSettings.panelTlsPathsRequired'), 'error');
    return;
  }
  testing.value = true;
  try {
    const managedDomain = activeManagedCertDomain.value;
    const res = await request<{ success?: boolean; certInfo?: PanelTLSCertInfo; message?: string; error?: string }>(
      API_ENDPOINTS.SYSTEM_TLS_TEST,
      {
        method: 'POST',
        body: JSON.stringify({
          certFile,
          keyFile,
          ...(managedDomain ? { managedCertDomain: managedDomain } : {}),
        }),
      },
    );
    if (res?.success === false) {
      showToast(res.message || res.error || t('systemSettings.panelTlsVerifyFailed'), 'error');
      return;
    }
    previewCertInfo.value = res?.certInfo ?? null;
    showToast(t('systemSettings.panelTlsVerifySuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('systemSettings.panelTlsVerifyFailed'), 'error');
  } finally {
    testing.value = false;
  }
}

async function handleSaveTls(): Promise<void> {
  const certFile = formCertFile.value.trim();
  const keyFile = formKeyFile.value.trim();
  if (formEnabled.value && (!certFile || !keyFile)) {
    showToast(t('systemSettings.panelTlsPathsRequired'), 'error');
    return;
  }
  saving.value = true;
  try {
    const managedDomain = activeManagedCertDomain.value;
    const res = await request<{
      success?: boolean;
      appliedImmediately?: boolean;
      restartRequired?: boolean;
      message?: string;
      error?: string;
      tls?: PanelTLSStatus;
    }>(API_ENDPOINTS.SYSTEM_TLS, {
      method: 'PUT',
      body: JSON.stringify({
        enabled: formEnabled.value,
        certFile,
        keyFile,
        ...(managedDomain ? { managedCertDomain: managedDomain } : {}),
      }),
    });
    if (res?.success === false) {
      showToast(res.message || res.error || t('systemSettings.panelTlsSaveFailed'), 'error');
      return;
    }
    if (res?.tls) {
      applyStatusPayload(res.tls);
    }
    previewCertInfo.value = null;
    showToast(res?.message || t('systemSettings.panelTlsVerifySuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('systemSettings.panelTlsSaveFailed'), 'error');
  } finally {
    saving.value = false;
  }
}

async function handleReloadCert(): Promise<void> {
  reloading.value = true;
  try {
    const res = await request<{ success?: boolean; tls?: PanelTLSStatus; message?: string; error?: string }>(
      API_ENDPOINTS.SYSTEM_TLS_RELOAD,
      { method: 'POST', body: '{}' },
    );
    if (res?.success === false) {
      showToast(res.message || res.error || t('systemSettings.panelTlsReloadFailed'), 'error');
      return;
    }
    if (res?.tls) {
      applyStatusPayload(res.tls);
    }
    previewCertInfo.value = null;
    showToast(t('systemSettings.panelTlsReloadSuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('systemSettings.panelTlsReloadFailed'), 'error');
  } finally {
    reloading.value = false;
  }
}

function openRestartModal(): void {
  if (status.value.desktopMode || restarting.value) return;
  restartModalOpen.value = true;
}

async function confirmRestartServer(): Promise<void> {
  if (restarting.value) return;
  restarting.value = true;
  try {
    const res = await request<{
      success?: boolean;
      restarting?: boolean;
      nextScheme?: string;
      message?: string;
      error?: string;
    }>(API_ENDPOINTS.SYSTEM_RESTART, {
      method: 'POST',
      body: '{}',
    });
    if (res?.success === false) {
      showToast(res.message || res.error || t('systemSettings.panelTlsRestartFailed'), 'error');
      return;
    }
    restartModalOpen.value = false;
    showToast(res?.message || t('systemSettings.panelTlsRestartSuccessToast'), 'success');

    const nextScheme = res?.nextScheme === 'https' ? 'https' : 'http';
    if (typeof window !== 'undefined' && window.location?.host) {
      const target = `${nextScheme}://${window.location.host}${window.location.pathname || ''}${window.location.search || ''}`;
      redirectUrl.value = target;
      clearRedirectTimer();
      redirectTimer = setTimeout(() => {
        try {
          window.location.assign(target);
        } catch {
          // Ignore navigation errors in headless/test environments
        }
      }, 1500);
    }
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('systemSettings.panelTlsRestartFailed'), 'error');
  } finally {
    restarting.value = false;
  }
}

onMounted(loadStatus);
onUnmounted(clearRedirectTimer);
</script>

<template>
  <SettingCard
    v-if="!hideCard"
    :description="t('systemSettings.panelTlsDesc')"
    :no-margin="!hasBodyContent"
    :title="t('systemSettings.panelTlsTitle')"
    flush
  >
    <template #icon>
      <ShieldCheck v-if="!loading && status.active" class="h-4 w-4 text-emerald-500" />
      <ShieldOff v-else class="h-4 w-4" />
    </template>
    <template #actions>
      <span v-if="loading" class="bezel-header-badge font-medium">
        <Loader2 class="h-3 w-3 animate-spin" />
        {{ t('common.loading') }}
      </span>
      <template v-else>
        <span
          v-if="status.active && !status.restartRequired"
          class="inline-flex h-7 items-center px-2.5 rounded-md border bg-status-success-bg text-status-success border-status-success-border text-xs font-medium"
          data-testid="panel-tls-active-badge"
        >
          {{ t('systemSettings.panelTlsBadgeHttps') }}
        </span>
        <span v-if="status.managedByEnv" class="bezel-header-badge font-medium" data-testid="panel-tls-env-badge">
          {{ t('systemSettings.panelTlsBadgeEnvManaged') }}
        </span>
        <span
          v-if="status.restartRequired"
          class="inline-flex h-7 items-center px-2.5 rounded-md border border-status-warning-border bg-status-warning-bg text-status-warning text-xs font-medium"
          data-testid="panel-tls-restart-badge"
        >
          {{ t('systemSettings.panelTlsBadgeRestartRequired') }}
        </span>
        <Switch
          v-if="!isLocked"
          :aria-label="t('systemSettings.panelTlsEnableLabel')"
          :model-value="formEnabled"
          data-testid="panel-tls-enable-switch"
          @update:model-value="formEnabled = Boolean($event)"
        />
      </template>
    </template>

    <div v-if="hasBodyContent" class="bezel-sections text-xs">
      <div
        v-if="status.disabledByEnv || status.managedByEnv || status.restartRequired || status.lastError || redirectUrl"
        class="space-y-3"
      >
        <div v-if="status.disabledByEnv" class="callout-warning" data-testid="panel-tls-disabled-env-notice">
          {{ t('systemSettings.panelTlsDisabledByEnvNotice') }}
        </div>
        <div
          v-else-if="status.managedByEnv"
          class="rounded-md border border-line bg-inset/60 px-3.5 py-2.5 text-fg-muted leading-relaxed"
          data-testid="panel-tls-env-notice"
        >
          {{ t('systemSettings.panelTlsEnvManagedNotice') }}
        </div>

        <div v-if="status.restartRequired" class="callout-warning" data-testid="panel-tls-restart-notice">
          {{ t('systemSettings.panelTlsRestartRequiredNotice') }}
        </div>

        <div v-if="status.lastError" class="callout-danger" data-testid="panel-tls-last-error">
          {{ t('systemSettings.panelTlsLastErrorLabel', { error: status.lastError }) }}
        </div>

        <div
          v-if="redirectUrl"
          class="callout-success flex flex-wrap items-center justify-between gap-2"
          data-testid="panel-tls-redirect-banner"
        >
          <span>{{ t('systemSettings.panelTlsRestartRedirectBanner', { url: redirectUrl }) }}</span>
          <a :href="redirectUrl" class="inline-flex items-center gap-1 font-semibold underline">
            <span>{{ t('systemSettings.panelTlsRestartOpenNow', { url: redirectUrl }) }}</span>
            <ExternalLink class="h-3.5 w-3.5" />
          </a>
        </div>
      </div>

      <template v-if="showEditableForm">
        <div v-if="managedCerts.length > 0" class="space-y-1.5">
          <Label class="text-xs font-medium text-fg" for="panel-tls-managed-cert-select">
            {{ t('systemSettings.panelTlsManagedCertLabel') }}
          </Label>
          <Select v-model="activeManagedCertSelectValue">
            <SelectTrigger
              id="panel-tls-managed-cert-select"
              class="font-mono"
              data-testid="panel-tls-managed-cert-select"
              size="sm"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__manual__">{{ t('systemSettings.panelTlsManagedCertManualOption') }}</SelectItem>
              <SelectItem v-for="mc in managedCerts" :key="mc.domain" :value="mc.domain">
                {{ t('systemSettings.panelTlsManagedCertOption', { domain: mc.domain, days: mc.daysLeft }) }}
              </SelectItem>
            </SelectContent>
          </Select>
          <p class="text-[11px] text-fg-muted">{{ t('systemSettings.panelTlsManagedCertHint') }}</p>
        </div>

        <div class="grid gap-4 md:grid-cols-2">
          <div>
            <div class="flex min-h-5 items-center gap-1 mb-1.5">
              <Label for="panel-tls-cert-file">{{ t('systemSettings.panelTlsCertFileLabel') }}</Label>
              <SettingHelpTip :content="t('systemSettings.panelTlsPathsHint')" />
            </div>
            <Input
              id="panel-tls-cert-file"
              v-model="formCertFile"
              :placeholder="t('systemSettings.panelTlsCertFilePlaceholder')"
              class="font-mono text-xs"
              data-testid="panel-tls-cert-input"
            />
          </div>
          <div>
            <div class="flex min-h-5 items-center mb-1.5">
              <Label for="panel-tls-key-file">{{ t('systemSettings.panelTlsKeyFileLabel') }}</Label>
            </div>
            <Input
              id="panel-tls-key-file"
              v-model="formKeyFile"
              :placeholder="t('systemSettings.panelTlsKeyFilePlaceholder')"
              class="font-mono text-xs"
              data-testid="panel-tls-key-input"
            />
          </div>
        </div>
      </template>

      <div
        v-else-if="status.managedByEnv && (status.certFile || status.keyFile)"
        class="grid gap-2 sm:grid-cols-2 text-[11px]"
      >
        <div class="min-w-0">
          <div class="text-fg-muted mb-0.5">{{ t('systemSettings.panelTlsCertFileLabel') }}</div>
          <div class="font-mono text-fg break-all">{{ status.certFile || '-' }}</div>
        </div>
        <div class="min-w-0">
          <div class="text-fg-muted mb-0.5">{{ t('systemSettings.panelTlsKeyFileLabel') }}</div>
          <div class="font-mono text-fg break-all">{{ status.keyFile || '-' }}</div>
        </div>
      </div>

      <div v-if="displayedCertInfo" class="space-y-2" data-testid="panel-tls-cert-info">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="inline-flex items-center gap-1.5 font-medium text-fg">
            <CheckCircle2 class="h-3.5 w-3.5 text-emerald-500" />
            <span>
              {{
                isPreviewInfo
                  ? t('systemSettings.panelTlsPreviewCertInfoTitle')
                  : t('systemSettings.panelTlsCertInfoTitle')
              }}
            </span>
          </div>
          <span
            :class="
              displayedCertInfo.daysLeft >= 0
                ? 'bg-status-success-bg text-status-success border-status-success-border'
                : 'bg-status-danger-bg text-status-danger border-status-danger-border'
            "
            class="inline-flex items-center px-2 py-0.5 rounded-sm border text-[11px] font-medium"
          >
            {{
              displayedCertInfo.daysLeft >= 0
                ? t('systemSettings.panelTlsDaysLeft', { days: displayedCertInfo.daysLeft })
                : t('systemSettings.panelTlsExpired')
            }}
          </span>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-x-4 gap-y-1.5 text-[11px]">
          <div class="min-w-0">
            <span class="text-fg-muted">{{ t('systemSettings.panelTlsSubjectLabel') }}: </span>
            <span class="font-mono text-fg break-all">{{ displayedCertInfo.subject || '-' }}</span>
          </div>
          <div class="min-w-0">
            <span class="text-fg-muted">{{ t('systemSettings.panelTlsIssuerLabel') }}: </span>
            <span class="font-mono text-fg break-all">{{ displayedCertInfo.issuer || '-' }}</span>
          </div>
          <div v-if="displayedSans" class="min-w-0 sm:col-span-2">
            <span class="text-fg-muted">{{ t('systemSettings.panelTlsSanLabel') }}: </span>
            <span class="font-mono text-fg break-all">{{ displayedSans }}</span>
          </div>
          <div class="min-w-0">
            <span class="text-fg-muted">{{ t('systemSettings.panelTlsValidUntilLabel') }}: </span>
            <span class="font-mono text-fg">{{ displayedCertInfo.notAfter.slice(0, 19).replace('T', ' ') }} UTC</span>
          </div>
          <div v-if="status.lastReloadAt && !isPreviewInfo" class="min-w-0">
            <span class="font-mono text-fg-muted">
              {{
                t('systemSettings.panelTlsLastReloadLabel', {
                  time: status.lastReloadAt.slice(0, 19).replace('T', ' ') + ' UTC',
                })
              }}
            </span>
          </div>
          <div class="min-w-0 sm:col-span-2">
            <span class="text-fg-muted">{{ t('systemSettings.panelTlsFingerprintLabel') }}: </span>
            <span class="font-mono text-fg-muted break-all">{{ displayedCertInfo.fingerprintSha256 }}</span>
          </div>
        </div>
      </div>

      <div v-if="!status.disabledByEnv" class="flex flex-wrap items-center justify-between gap-2">
        <span v-if="status.listenAddr" class="font-mono text-[11px] text-fg-muted">
          {{ t('systemSettings.panelTlsListenAddrLabel', { addr: status.listenAddr }) }}
        </span>
        <div class="flex flex-wrap items-center gap-2 ml-auto">
          <Button
            v-if="showEditableForm"
            :disabled="testing"
            data-testid="panel-tls-verify-btn"
            size="sm"
            type="button"
            variant="secondary"
            @click="handleVerifyPaths"
          >
            <Loader2 v-if="testing" class="h-3.5 w-3.5 animate-spin" />
            <span>{{
              testing ? t('systemSettings.panelTlsVerifyingBtn') : t('systemSettings.panelTlsVerifyBtn')
            }}</span>
          </Button>
          <Button
            v-if="!isLocked && (formEnabled || hasPendingToggleChange)"
            :disabled="saving"
            :variant="status.restartRequired ? 'secondary' : 'default'"
            data-testid="panel-tls-save-btn"
            size="sm"
            type="button"
            @click="handleSaveTls"
          >
            <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin" />
            <span>{{ saving ? t('systemSettings.panelTlsSavingBtn') : t('systemSettings.panelTlsSaveBtn') }}</span>
          </Button>
          <Button
            v-if="status.active"
            :disabled="reloading"
            data-testid="panel-tls-reload-btn"
            size="sm"
            type="button"
            variant="secondary"
            @click="handleReloadCert"
          >
            <RefreshCw :class="{ 'animate-spin': reloading }" class="h-3.5 w-3.5" />
            <span>{{
              reloading ? t('systemSettings.panelTlsReloadingBtn') : t('systemSettings.panelTlsReloadBtn')
            }}</span>
          </Button>
          <Button
            v-if="!status.desktopMode && (status.active || status.restartRequired || status.managedByEnv)"
            :disabled="restarting"
            :variant="status.restartRequired ? 'default' : 'secondary'"
            data-testid="panel-tls-restart-btn"
            size="sm"
            type="button"
            @click="openRestartModal"
          >
            <RotateCw :class="{ 'animate-spin': restarting }" class="h-3.5 w-3.5" />
            <span>
              {{
                restarting
                  ? t('systemSettings.panelTlsRestartingBtn')
                  : status.restartRequired
                    ? t('systemSettings.panelTlsRestartApplyBtn')
                    : t('systemSettings.panelTlsRestartBtn')
              }}
            </span>
          </Button>
        </div>
      </div>
    </div>

    <Dialog v-model:open="restartModalOpen">
      <DialogContent :aria-describedby="undefined" size="md">
        <DialogHeader>
          <div class="flex items-center justify-between gap-3">
            <DialogTitle class="truncate">{{ t('systemSettings.panelTlsRestartDialogTitle') }}</DialogTitle>
            <DialogCloseButton :disabled="restarting" @click="restartModalOpen = false" />
          </div>
        </DialogHeader>
        <DialogBody class="p-0 sm:p-0">
          <div class="bezel-sections text-xs">
            <p class="text-fg-muted leading-relaxed">
              {{ t('systemSettings.panelTlsRestartDialogDesc') }}
            </p>
            <div v-if="targetUrlPreview" class="space-y-1">
              <div class="text-[11px] text-fg-muted">{{ t('systemSettings.panelTlsRestartTargetUrlLabel') }}</div>
              <div class="font-mono text-fg break-all">{{ targetUrlPreview }}</div>
            </div>
            <div v-if="targetRestartScheme === 'https'">
              <div class="callout-warning">
                {{ t('systemSettings.panelTlsRestartSelfSignedHint') }}
              </div>
            </div>
          </div>
        </DialogBody>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="restartModalOpen = false">
            {{ t('actions.cancel') }}
          </Button>
          <Button
            :disabled="restarting"
            data-testid="panel-tls-restart-confirm-btn"
            type="button"
            variant="default"
            @click="confirmRestartServer"
          >
            <Loader2 v-if="restarting" class="h-3.5 w-3.5 animate-spin shrink-0" />
            <span>{{
              restarting ? t('systemSettings.panelTlsRestartingBtn') : t('systemSettings.panelTlsRestartConfirmBtn')
            }}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </SettingCard>
</template>
