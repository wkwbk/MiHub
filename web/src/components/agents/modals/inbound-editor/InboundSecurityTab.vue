<script setup lang="ts">
import { Radar, Search } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { FINGERPRINT_OPTIONS, TLS_VERSION_OPTIONS } from '../../constants.js';
import type { RealityScanResult, WorkerInfo } from '../../types.js';
import {
  AUTO_TLS_SENTINEL,
  MANUAL_CERT_SENTINEL,
  type InboundEditorFormState,
} from './useInboundEditorForm.js';

defineProps<{
  form: InboundEditorFormState;
  allowedSecurityOptions: Array<{ value: string; label: string }>;
  supportsSelfSignedTls: boolean;
  supportsSniMux: boolean;
  formWorker: WorkerInfo | null;
  formWorkerCertOptions: Array<{ value: string; label: string }>;
  selectedTlsCertDomain: string;
  issueCertDomain: string;
  issueCertEmail: string;
  issuingCert: boolean;
  generatingKeys: boolean;
  scanningReality: boolean;
  realityScanResult: RealityScanResult | null;
}>();

const emit = defineEmits<{
  'select-tls-cert': [domain: string];
  'update:issue-cert-domain': [value: string];
  'update:issue-cert-email': [value: string];
  'issue-worker-cert': [];
  'open-cloudflare-certs': [];
  'scan-reality-target': [];
  'open-reality-scanner': [];
  'generate-reality-keys': [];
  'generate-random-short-id': [];
}>();

const { t } = useI18n();
</script>

<template>
  <div class="space-y-3">
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.securityLayerLabel') }}</span>
      <Select
        :model-value="form.security"
        @update:model-value="(val) => { form.security = String(val) as typeof form.security; }"
      >
        <SelectTrigger size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="opt in allowedSecurityOptions" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <div
      v-if="supportsSniMux && (form.security === 'tls' || form.security === 'reality') && form.network === 'tcp'"
      class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
    >
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.sniMuxLabel') }}</span>
      <div class="flex flex-wrap items-center gap-2.5">
        <Switch v-model="form.sniMux" :aria-label="t('agents.modals.inboundEditor.sniMuxAria')" />
        <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.sniMuxHint') }}</span>
      </div>
    </div>

    <template v-if="form.security === 'tls'">
      <div class="border-t border-line pt-3 space-y-3">
        <div
          v-if="supportsSelfSignedTls"
          class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
        >
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.selfSignedLabel') }}</span>
          <div class="flex flex-wrap items-center gap-2.5">
            <Switch v-model="form.tlsAllowInsecure" :aria-label="t('agents.modals.inboundEditor.selfSignedAria')" />
            <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.selfSignedHint') }}</span>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.issuedCertsLabel') }}</span>
          <div class="space-y-1">
            <Select
              :model-value="selectedTlsCertDomain || MANUAL_CERT_SENTINEL"
              @update:model-value="
                (val) => emit('select-tls-cert', val === MANUAL_CERT_SENTINEL ? '' : String(val ?? ''))
              "
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in formWorkerCertOptions"
                  :key="opt.value || MANUAL_CERT_SENTINEL"
                  :value="opt.value || MANUAL_CERT_SENTINEL"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
            <div class="flex flex-wrap items-center justify-between gap-2 text-[11px]">
              <span class="text-fg-muted">
                {{
                  (formWorker?.certs?.length || 0) > 0
                    ? t('agents.modals.inboundEditor.workerCertsCount', { count: formWorker?.certs?.length || 0 })
                    : t('agents.modals.inboundEditor.noManagedCertsHint')
                }}
              </span>
              <button
                type="button"
                class="text-sky-600 dark:text-sky-400 hover:underline"
                @click="emit('open-cloudflare-certs')"
              >
                {{ t('agents.modals.inboundEditor.cfWildcardLink') }}
              </button>
            </div>
          </div>
        </div>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">ServerName</span>
          <input
            v-model="form.tlsServerName"
            type="text"
            placeholder="bing.com"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
          />
        </label>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">ALPN / uTLS</span>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <input
              v-model="form.tlsAlpn"
              type="text"
              placeholder="h2,http/1.1"
              class="h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
            <Select v-model="form.tlsFingerprint">
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in FINGERPRINT_OPTIONS" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tlsVersionRangeLabel') }}</span>
          <div class="grid grid-cols-2 gap-2">
            <Select
              :model-value="form.tlsMinVersion || AUTO_TLS_SENTINEL"
              @update:model-value="
                (val) => {
                  form.tlsMinVersion = val === AUTO_TLS_SENTINEL ? '' : String(val ?? '');
                }
              "
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in TLS_VERSION_OPTIONS"
                  :key="opt.value || AUTO_TLS_SENTINEL"
                  :value="opt.value || AUTO_TLS_SENTINEL"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
            <Select
              :model-value="form.tlsMaxVersion || AUTO_TLS_SENTINEL"
              @update:model-value="
                (val) => {
                  form.tlsMaxVersion = val === AUTO_TLS_SENTINEL ? '' : String(val ?? '');
                }
              "
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in TLS_VERSION_OPTIONS"
                  :key="opt.value || AUTO_TLS_SENTINEL"
                  :value="opt.value || AUTO_TLS_SENTINEL"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">CipherSuites</span>
          <input
            v-model="form.tlsCipherSuites"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.cipherSuitesPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.secSwitchesOcspLabel') }}</span>
          <div class="flex flex-wrap items-center gap-3">
            <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
              <Switch v-model="form.tlsRejectUnknownSni" />
              <span>{{ t('agents.modals.inboundEditor.rejectUnknownSni') }}</span>
            </label>
            <span class="text-fg-muted">OCSP Stapling (s):</span>
            <input
              v-model.number="form.tlsOcspStapling"
              type="number"
              min="0"
              class="w-24 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.certInputModeLabel') }}</span>
          <div class="inline-flex rounded-md border border-line bg-inset p-0.5 w-fit">
            <button
              type="button"
              class="px-2.5 py-1 rounded text-[11px] font-medium"
              :class="form.tlsCertMode === 'file' ? 'bg-active text-fg' : 'text-fg-muted'"
              @click="form.tlsCertMode = 'file'"
            >
              {{ t('agents.modals.inboundEditor.certModeFile') }}
            </button>
            <button
              type="button"
              class="px-2.5 py-1 rounded text-[11px] font-medium"
              :class="form.tlsCertMode === 'content' ? 'bg-active text-fg' : 'text-fg-muted'"
              @click="form.tlsCertMode = 'content'"
            >
              {{ t('agents.modals.inboundEditor.certModeContent') }}
            </button>
          </div>
        </div>

        <template v-if="form.tlsCertMode === 'file'">
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.certFileLabel') }}</span>
            <input
              v-model="form.tlsCertFile"
              type="text"
              :placeholder="t('agents.modals.inboundEditor.certFilePlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.keyFileLabel') }}</span>
            <input
              v-model="form.tlsKeyFile"
              type="text"
              :placeholder="t('agents.modals.inboundEditor.keyFilePlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
          </label>
        </template>
        <template v-else>
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right pt-1.5">{{ t('agents.modals.inboundEditor.certPemLabel') }}</span>
            <Textarea
              v-model="form.tlsCertPem"
              rows="3"
              placeholder="-----BEGIN CERTIFICATE-----"
              class="py-1.5 text-xs font-mono"
            />
          </label>
          <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
            <span class="text-fg-muted sm:text-right pt-1.5">{{ t('agents.modals.inboundEditor.keyPemLabel') }}</span>
            <Textarea
              v-model="form.tlsKeyPem"
              rows="3"
              placeholder="-----BEGIN PRIVATE KEY-----"
              class="py-1.5 text-xs font-mono"
            />
          </label>
        </template>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">ECH ServerKeys</span>
          <input
            v-model="form.tlsEchServerKeys"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.echServerKeysPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">ECH ConfigList</span>
          <input
            v-model="form.tlsEchConfigList"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.echConfigListPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>

        <div class="modal-section-card rounded-md p-3.5 space-y-2.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-medium text-fg">{{ t('agents.modals.inboundEditor.http01BannerTitle') }}</span>
            <span class="text-[11px] text-fg-muted font-mono">./certs/{domain}/</span>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-12 gap-2">
            <input
              :value="issueCertDomain"
              type="text"
              :placeholder="t('agents.modals.inboundEditor.http01DomainPlaceholder')"
              class="sm:col-span-5 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
              @input="emit('update:issue-cert-domain', ($event.target as HTMLInputElement).value)"
            />
            <input
              :value="issueCertEmail"
              type="email"
              :placeholder="t('agents.modals.inboundEditor.http01EmailPlaceholder')"
              class="sm:col-span-4 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
              @input="emit('update:issue-cert-email', ($event.target as HTMLInputElement).value)"
            />
            <button
              type="button"
              class="sm:col-span-3 inline-flex h-8 px-3 items-center justify-center rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover disabled:opacity-50"
              :disabled="issuingCert || !form.workerId"
              @click="emit('issue-worker-cert')"
            >
              {{ issuingCert ? t('agents.modals.inboundEditor.issuingCert') : t('agents.modals.inboundEditor.issueCertBtn') }}
            </button>
          </div>
        </div>
      </div>
    </template>

    <template v-else-if="form.security === 'reality'">
      <div class="border-t border-line pt-3 space-y-3">
        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.debugXverLabel') }}</span>
          <div class="flex flex-wrap items-center gap-3">
            <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
              <Switch v-model="form.realityShow" />
              <span>{{ t('agents.modals.inboundEditor.showHandshakeLog') }}</span>
            </label>
            <span class="text-fg-muted">xver:</span>
            <input
              v-model.number="form.realityXver"
              type="number"
              min="0"
              max="2"
              class="w-20 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.realityDestLabel') }}</span>
          <div class="flex flex-wrap gap-1.5">
            <input
              v-model="form.realityDest"
              type="text"
              placeholder="www.microsoft.com:443"
              class="w-full sm:w-auto sm:flex-1 sm:min-w-45 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
            <button
              type="button"
              class="inline-flex h-8 px-2.5 items-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50"
              :disabled="scanningReality"
              @click="emit('scan-reality-target')"
            >
              <Radar class="h-3.5 w-3.5" />
              {{ scanningReality ? t('agents.modals.inboundEditor.probingReality') : t('agents.modals.inboundEditor.probeRealityBtn') }}
            </button>
            <button
              type="button"
              class="inline-flex h-8 px-2.5 items-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-medium text-fg hover:bg-hover"
              @click="emit('open-reality-scanner')"
            >
              <Search class="h-3.5 w-3.5" />
              {{ t('agents.modals.inboundEditor.discoverTargetsBtn') }}
            </button>
          </div>
        </div>

        <div
          v-if="realityScanResult"
          class="sm:ml-34 rounded-md border p-2.5 text-[11px] space-y-1"
          :class="
            realityScanResult.feasible
              ? 'border-status-success-border bg-status-success-bg/50'
              : 'border-status-warning-border bg-status-warning-bg/50'
          "
        >
          <div class="flex items-center justify-between font-medium">
            <span>{{
              realityScanResult.feasible
                ? t('agents.modals.inboundEditor.realityScanOk')
                : `⚠️ ${
                    realityScanResult.cloudflare
                      ? t('agents.modals.inboundEditor.realityScanCloudflareExcluded')
                      : realityScanResult.reason || t('agents.modals.inboundEditor.realityScanNotRecommendedFallback')
                  }`
            }}</span>
            <span class="font-mono">{{ realityScanResult.latencyMs }} ms</span>
          </div>
          <div class="font-mono text-fg-muted flex flex-wrap gap-x-3 gap-y-0.5">
            <span>TLS: {{ realityScanResult.tlsVersion || '-' }}</span>
            <span>ALPN: {{ realityScanResult.alpn || '-' }}</span>
            <span>Curve: {{ realityScanResult.curveID || '-' }}</span>
            <span>{{ t('agents.modals.inboundEditor.realityCertChainLabel', { bytes: realityScanResult.certChainBytes }) }}</span>
          </div>
        </div>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">ServerNames</span>
          <input
            v-model="form.realityServerNames"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.realityServerNamesPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.keypairActionLabel') }}</span>
          <div>
            <button
              type="button"
              class="inline-flex h-7 px-2.5 items-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50"
              :disabled="generatingKeys"
              @click="emit('generate-reality-keys')"
            >
              {{ generatingKeys ? t('agents.modals.inboundEditor.generatingKeys') : t('agents.modals.inboundEditor.generateRealityKeypair') }}
            </button>
          </div>
        </div>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">PrivateKey</span>
          <input
            v-model="form.realityPrivateKey"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.autoGeneratePlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">PublicKey</span>
          <input
            v-model="form.realityPublicKey"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.autoGeneratePlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">ShortIds</span>
          <div class="flex gap-1.5">
            <input
              v-model="form.realityShortIds"
              type="text"
              :placeholder="t('agents.modals.inboundEditor.autoGenerateCommaPlaceholder')"
              class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
            <button
              type="button"
              class="inline-flex h-8 px-2.5 items-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg shrink-0"
              @click="emit('generate-random-short-id')"
            >
              {{ t('agents.modals.inboundEditor.randomBtn') }}
            </button>
          </div>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">Fingerprint</span>
          <Select v-model="form.realityFingerprint">
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in FINGERPRINT_OPTIONS" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">SpiderX</span>
          <input
            v-model="form.realitySpiderX"
            type="text"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>

        <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.clientConstraintsLabel') }}</span>
          <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
            <input
              v-model.number="form.realityMaxTimeDiff"
              type="number"
              min="0"
              placeholder="maxTimediff(ms)"
              class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
            <input
              v-model="form.realityMinClientVer"
              type="text"
              placeholder="minClientVer"
              class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
            <input
              v-model="form.realityMaxClientVer"
              type="text"
              placeholder="maxClientVer"
              class="h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            />
          </div>
        </div>

        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">ML-DSA-65 Seed</span>
          <input
            v-model="form.realityMldsa65Seed"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.mldsa65SeedPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">ML-DSA-65 Verify</span>
          <input
            v-model="form.realityMldsa65Verify"
            type="text"
            :placeholder="t('agents.modals.inboundEditor.mldsa65VerifyPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
      </div>
    </template>

    <div v-else class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.securityNoteLabel') }}</span>
      <p class="text-fg-muted">{{ t('agents.modals.inboundEditor.securityDisabledNote') }}</p>
    </div>
  </div>
</template>
