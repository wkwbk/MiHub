<script lang="ts" setup>
import { computed, ref } from 'vue';
import { AlertTriangle, ChevronDown, Plus, Radar, Search } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { SegmentedControl } from '@/components/ui/segmented-control/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { FINGERPRINT_OPTIONS, TLS_VERSION_OPTIONS } from '../../constants.js';
import type { CertKeyType, RealityScanResult, WorkerInfo } from '../../types.js';
import InboundFormField from './InboundFormField.vue';
import { AUTO_TLS_SENTINEL, type InboundEditorFormState, MANUAL_CERT_SENTINEL } from './useInboundEditorForm.js';

const props = defineProps<{
  form: InboundEditorFormState;
  allowedSecurityOptions: Array<{ value: string; label: string }>;
  supportsSelfSignedTls: boolean;
  supportsSniMux: boolean;
  formWorker: WorkerInfo | null;
  formWorkerCertOptions: Array<{ value: string; label: string }>;
  selectedTlsCertDomain: string;
  issueCertDomain: string;
  issueCertEmail: string;
  issueCertKeyType: CertKeyType;
  issuingCert: boolean;
  generatingKeys: boolean;
  scanningReality: boolean;
  realityScanResult: RealityScanResult | null;
}>();

const emit = defineEmits<{
  'select-tls-cert': [domain: string];
  'update:issue-cert-domain': [value: string];
  'update:issue-cert-email': [value: string];
  'update:issue-cert-key-type': [value: CertKeyType];
  'issue-worker-cert': [];
  'scan-reality-target': [];
  'open-reality-scanner': [];
  'generate-reality-keys': [];
  'generate-random-short-id': [];
}>();

const { t } = useI18n();
const showHttp01Drawer = ref(false);
const showTlsExpert = ref(false);
const showRealityExpert = ref(false);

const keyTypeOptions = computed<Array<{ value: CertKeyType; label: string }>>(() => [
  { value: 'ecdsa256', label: t('agents.modals.cloudflare.keyTypeEcdsa256') },
  { value: 'ecdsa384', label: t('agents.modals.cloudflare.keyTypeEcdsa384') },
  { value: 'rsa2048', label: t('agents.modals.cloudflare.keyTypeRsa2048') },
]);

const canShowSniMux = computed(
  () =>
    props.supportsSniMux &&
    (props.form.security === 'tls' || props.form.security === 'reality') &&
    props.form.network === 'tcp',
);

const managedCertCountHint = computed(() => {
  if ((props.formWorker?.certs?.length || 0) > 0) {
    return t('agents.modals.inboundEditor.workerCertsCount', { count: props.formWorker?.certs?.length || 0 });
  }
  if (props.formWorkerCertOptions.length > 1) {
    return t('agents.modals.inboundEditor.masterCertsAvailableHint', {
      count: props.formWorkerCertOptions.length - 1,
    });
  }
  return t('agents.modals.inboundEditor.noManagedCertsHint');
});

const tlsExpertCustomCount = computed(() => {
  let count = 0;
  if (props.form.tlsFingerprint && props.form.tlsFingerprint !== 'chrome') count += 1;
  if (props.form.tlsMinVersion) count += 1;
  if (props.form.tlsMaxVersion) count += 1;
  if (props.form.tlsCipherSuites.trim()) count += 1;
  if (props.form.tlsRejectUnknownSni) count += 1;
  if (props.form.tlsOcspStapling > 0) count += 1;
  if (props.form.tlsEchServerKeys.trim()) count += 1;
  if (props.form.tlsEchConfigList.trim()) count += 1;
  return count;
});

const realityExpertCustomCount = computed(() => {
  let count = 0;
  if (props.form.realityShow) count += 1;
  if (props.form.realityXver > 0) count += 1;
  if (props.form.realityMaxTimeDiff > 0) count += 1;
  if (props.form.realityMinClientVer.trim()) count += 1;
  if (props.form.realityMaxClientVer.trim()) count += 1;
  if (props.form.realityMldsa65Seed.trim()) count += 1;
  if (props.form.realityMldsa65Verify.trim()) count += 1;
  return count;
});
</script>

<template>
  <div class="space-y-3.5">
    <!-- Security Layer Selector & SNI Mux -->
    <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
      <InboundFormField :label="t('agents.modals.inboundEditor.securityLayerLabel')" class="sm:col-span-12">
        <Select
          :model-value="form.security"
          @update:model-value="
            (val) => {
              form.security = String(val) as typeof form.security;
            }
          "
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
      </InboundFormField>

      <div v-if="canShowSniMux" class="sm:col-span-12">
        <label class="setting-switch-card cursor-pointer select-none">
          <div class="flex items-center gap-1.5 min-w-0">
            <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.sniMuxLabel') }}</span>
            <SettingHelpTip :content="t('agents.modals.inboundEditor.sniMuxHint')" />
          </div>
          <Switch v-model="form.sniMux" :aria-label="t('agents.modals.inboundEditor.sniMuxAria')" />
        </label>
      </div>
    </div>

    <!-- ==================== TLS MODE ==================== -->
    <template v-if="form.security === 'tls'">
      <div class="border-t border-line-subtle pt-3.5 space-y-3.5">
        <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
          <InboundFormField
            :hint="managedCertCountHint"
            :label="t('agents.modals.inboundEditor.issuedCertsLabel')"
            class="sm:col-span-12"
          >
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
          </InboundFormField>

          <div v-if="supportsSelfSignedTls" class="sm:col-span-12">
            <label class="setting-switch-card cursor-pointer select-none">
              <div class="min-w-0">
                <div class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.selfSignedLabel') }}</div>
                <p class="mt-0.5 text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.selfSignedHint') }}</p>
              </div>
              <Switch
                v-model="form.tlsAllowInsecure"
                :aria-label="t('agents.modals.inboundEditor.selfSignedAria')"
                class="shrink-0"
              />
            </label>
          </div>

          <InboundFormField class="sm:col-span-7" label="ServerName (SNI)">
            <Input v-model="form.tlsServerName" placeholder="bing.com" size="sm" type="text" />
          </InboundFormField>

          <InboundFormField class="sm:col-span-5" label="ALPN">
            <Input v-model="form.tlsAlpn" class="font-mono" placeholder="h2,http/1.1" size="sm" type="text" />
          </InboundFormField>
        </div>

        <!-- Certificate Input Card (File Paths vs PEM Content) -->
        <div class="rounded-md border border-line bg-inset/30 p-3 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.certInputModeLabel') }}</span>
            <SegmentedControl
              :model-value="form.tlsCertMode"
              :options="[
                { value: 'file', label: t('agents.modals.inboundEditor.certModeFile') },
                { value: 'content', label: t('agents.modals.inboundEditor.certModeContent') },
              ]"
              class="w-fit"
              item-class="px-2.5 text-[11px]"
              size="sm"
              @update:model-value="(val) => (form.tlsCertMode = val as 'file' | 'content')"
            />
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3 gap-y-3">
            <template v-if="form.tlsCertMode === 'file'">
              <InboundFormField :label="t('agents.modals.inboundEditor.certFileLabel')" class="sm:col-span-6">
                <Input
                  v-model="form.tlsCertFile"
                  :placeholder="t('agents.modals.inboundEditor.certFilePlaceholder')"
                  class="font-mono"
                  size="sm"
                  type="text"
                  @input="form.managedCertDomain = ''"
                />
              </InboundFormField>
              <InboundFormField :label="t('agents.modals.inboundEditor.keyFileLabel')" class="sm:col-span-6">
                <Input
                  v-model="form.tlsKeyFile"
                  :placeholder="t('agents.modals.inboundEditor.keyFilePlaceholder')"
                  class="font-mono"
                  size="sm"
                  type="text"
                  @input="form.managedCertDomain = ''"
                />
              </InboundFormField>
            </template>
            <template v-else>
              <InboundFormField :label="t('agents.modals.inboundEditor.certPemLabel')" class="sm:col-span-6">
                <Textarea
                  v-model="form.tlsCertPem"
                  class="py-1.5 text-xs font-mono"
                  placeholder="-----BEGIN CERTIFICATE-----"
                  rows="3"
                />
              </InboundFormField>
              <InboundFormField :label="t('agents.modals.inboundEditor.keyPemLabel')" class="sm:col-span-6">
                <Textarea
                  v-model="form.tlsKeyPem"
                  class="py-1.5 text-xs font-mono"
                  placeholder="-----BEGIN PRIVATE KEY-----"
                  rows="3"
                />
              </InboundFormField>
            </template>
          </div>
        </div>

        <!-- Progressive Disclosure 1: Online HTTP-01 Cert Issuance -->
        <div class="rounded-md border border-line bg-inset/25 overflow-hidden">
          <button
            class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left hover:bg-hover/40 transition-colors"
            type="button"
            @click="showHttp01Drawer = !showHttp01Drawer"
          >
            <div class="flex items-center gap-1.5 min-w-0">
              <Plus class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
              <span class="text-xs font-medium text-fg truncate">{{
                t('agents.modals.inboundEditor.http01DrawerTitle')
              }}</span>
            </div>
            <div class="flex items-center gap-2 shrink-0">
              <span class="hidden sm:inline font-mono text-[11px] text-fg-subtle">./certs/{domain}/</span>
              <ChevronDown
                :class="showHttp01Drawer ? 'rotate-180' : ''"
                class="h-3.5 w-3.5 text-fg-muted transition-transform"
              />
            </div>
          </button>

          <div v-if="showHttp01Drawer" class="border-t border-line-subtle p-3 grid grid-cols-1 sm:grid-cols-12 gap-2.5">
            <div class="sm:col-span-7">
              <Input
                :model-value="issueCertDomain"
                :placeholder="t('agents.modals.inboundEditor.http01DomainPlaceholder')"
                size="sm"
                type="text"
                @update:model-value="(val) => emit('update:issue-cert-domain', String(val ?? ''))"
              />
            </div>
            <div class="sm:col-span-5">
              <Select
                :model-value="issueCertKeyType"
                @update:model-value="(val) => emit('update:issue-cert-key-type', String(val) as CertKeyType)"
              >
                <SelectTrigger data-testid="inbound-http01-key-type-select" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in keyTypeOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="sm:col-span-8">
              <Input
                :model-value="issueCertEmail"
                :placeholder="t('agents.modals.inboundEditor.http01EmailPlaceholder')"
                size="sm"
                type="email"
                @update:model-value="(val) => emit('update:issue-cert-email', String(val ?? ''))"
              />
            </div>
            <div class="sm:col-span-4">
              <Button
                :disabled="issuingCert || !form.workerId"
                class="w-full"
                size="sm"
                type="button"
                variant="secondary"
                @click="emit('issue-worker-cert')"
              >
                {{
                  issuingCert
                    ? t('agents.modals.inboundEditor.issuingCert')
                    : t('agents.modals.inboundEditor.issueCertBtn')
                }}
              </Button>
            </div>
          </div>
        </div>

        <!-- Progressive Disclosure 2: Expert TLS & ECH Parameters -->
        <div class="rounded-md border border-line bg-inset/25 overflow-hidden">
          <button
            class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left hover:bg-hover/40 transition-colors"
            type="button"
            @click="showTlsExpert = !showTlsExpert"
          >
            <div class="flex items-center gap-2 min-w-0">
              <span class="text-xs font-medium text-fg-muted truncate">{{
                t('agents.modals.inboundEditor.tlsExpertDrawerTitle')
              }}</span>
              <Badge v-if="tlsExpertCustomCount > 0" size="2xs" variant="muted">
                {{ t('agents.modals.inboundEditor.customizedCountBadge', { count: tlsExpertCustomCount }) }}
              </Badge>
            </div>
            <ChevronDown
              :class="showTlsExpert ? 'rotate-180' : ''"
              class="h-3.5 w-3.5 shrink-0 text-fg-muted transition-transform"
            />
          </button>

          <div
            v-if="showTlsExpert"
            class="border-t border-line-subtle p-3 grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3"
          >
            <InboundFormField :label="t('agents.modals.inboundEditor.tlsFingerprintLabel')" class="sm:col-span-4">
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
            </InboundFormField>

            <InboundFormField :label="t('agents.modals.inboundEditor.tlsMinVersionLabel')" class="sm:col-span-4">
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
            </InboundFormField>

            <InboundFormField :label="t('agents.modals.inboundEditor.tlsMaxVersionLabel')" class="sm:col-span-4">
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
            </InboundFormField>

            <InboundFormField class="sm:col-span-8" label="CipherSuites">
              <Input
                v-model="form.tlsCipherSuites"
                :placeholder="t('agents.modals.inboundEditor.cipherSuitesPlaceholder')"
                class="font-mono"
                size="sm"
                type="text"
              />
            </InboundFormField>

            <InboundFormField :label="t('agents.modals.inboundEditor.ocspStaplingLabel')" class="sm:col-span-4">
              <div class="relative flex items-center">
                <Input v-model.number="form.tlsOcspStapling" class="pr-9 font-mono" min="0" size="sm" type="number" />
                <span class="pointer-events-none absolute right-2.5 text-[11px] text-fg-muted">
                  {{ t('agents.modals.inboundEditor.unitSeconds') }}
                </span>
              </div>
            </InboundFormField>

            <div class="sm:col-span-12">
              <label class="setting-switch-card cursor-pointer select-none">
                <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.rejectUnknownSni') }}</span>
                <Switch v-model="form.tlsRejectUnknownSni" />
              </label>
            </div>

            <InboundFormField class="sm:col-span-6" label="ECH ServerKeys">
              <Input
                v-model="form.tlsEchServerKeys"
                :placeholder="t('agents.modals.inboundEditor.echServerKeysPlaceholder')"
                class="font-mono"
                size="sm"
                type="text"
              />
            </InboundFormField>

            <InboundFormField class="sm:col-span-6" label="ECH ConfigList">
              <Input
                v-model="form.tlsEchConfigList"
                :placeholder="t('agents.modals.inboundEditor.echConfigListPlaceholder')"
                class="font-mono"
                size="sm"
                type="text"
              />
            </InboundFormField>
          </div>
        </div>
      </div>
    </template>

    <!-- ==================== REALITY MODE (Ordered by setup workflow!) ==================== -->
    <template v-else-if="form.security === 'reality'">
      <div class="border-t border-line-subtle pt-3.5 space-y-3.5">
        <!-- Step 1: Decoy Target (Dest) & Scanner -->
        <div class="space-y-2">
          <InboundFormField :label="t('agents.modals.inboundEditor.realityDestLabel')" class="sm:col-span-12">
            <div class="flex flex-wrap gap-2">
              <Input
                v-model="form.realityDest"
                class="w-full sm:w-auto sm:flex-1 sm:min-w-45 font-mono"
                placeholder="www.microsoft.com:443"
                size="sm"
                type="text"
              />
              <Button
                :disabled="scanningReality"
                size="sm"
                type="button"
                variant="secondary"
                @click="emit('scan-reality-target')"
              >
                <Radar class="h-3.5 w-3.5" />
                {{
                  scanningReality
                    ? t('agents.modals.inboundEditor.probingReality')
                    : t('agents.modals.inboundEditor.probeRealityBtn')
                }}
              </Button>
              <Button size="sm" type="button" variant="secondary" @click="emit('open-reality-scanner')">
                <Search class="h-3.5 w-3.5" />
                {{ t('agents.modals.inboundEditor.discoverTargetsBtn') }}
              </Button>
            </div>
          </InboundFormField>

          <div
            v-if="realityScanResult"
            :class="
              realityScanResult.feasible
                ? 'border-status-success-border bg-status-success-bg/50'
                : 'border-status-warning-border bg-status-warning-bg/50'
            "
            class="rounded-md border p-2.5 text-[11px] space-y-1"
          >
            <div class="flex items-center justify-between font-medium">
              <span class="inline-flex items-center gap-1.5 min-w-0">
                <AlertTriangle
                  v-if="!realityScanResult.feasible"
                  aria-hidden="true"
                  class="h-3.5 w-3.5 shrink-0 text-status-warning"
                />
                <span>{{
                  realityScanResult.feasible
                    ? t('agents.modals.inboundEditor.realityScanOk')
                    : realityScanResult.cloudflare
                      ? t('agents.modals.inboundEditor.realityScanCloudflareExcluded')
                      : realityScanResult.reason || t('agents.modals.inboundEditor.realityScanNotRecommendedFallback')
                }}</span>
              </span>
              <span class="font-mono">{{ realityScanResult.latencyMs }} ms</span>
            </div>
            <div class="font-mono text-fg-muted flex flex-wrap gap-x-3 gap-y-0.5">
              <span>TLS: {{ realityScanResult.tlsVersion || '-' }}</span>
              <span>ALPN: {{ realityScanResult.alpn || '-' }}</span>
              <span>Curve: {{ realityScanResult.curveID || '-' }}</span>
              <span>{{
                t('agents.modals.inboundEditor.realityCertChainLabel', { bytes: realityScanResult.certChainBytes })
              }}</span>
            </div>
          </div>
        </div>

        <!-- Step 2: ServerNames & Fingerprint -->
        <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
          <InboundFormField class="sm:col-span-8" label="ServerNames (SNI)">
            <Input
              v-model="form.realityServerNames"
              :placeholder="t('agents.modals.inboundEditor.realityServerNamesPlaceholder')"
              class="font-mono"
              size="sm"
              type="text"
            />
          </InboundFormField>

          <InboundFormField class="sm:col-span-4" label="Fingerprint">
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
          </InboundFormField>
        </div>

        <!-- Step 3: X25519 Keypair & ShortIds Card -->
        <div class="rounded-md border border-line bg-inset/30 p-3 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.keypairActionLabel') }}</span>
            <Button
              :disabled="generatingKeys"
              size="xs"
              type="button"
              variant="secondary"
              @click="emit('generate-reality-keys')"
            >
              {{
                generatingKeys
                  ? t('agents.modals.inboundEditor.generatingKeys')
                  : t('agents.modals.inboundEditor.generateRealityKeypair')
              }}
            </Button>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3 gap-y-3">
            <InboundFormField class="sm:col-span-6" label="PrivateKey">
              <Input
                v-model="form.realityPrivateKey"
                :placeholder="t('agents.modals.inboundEditor.autoGeneratePlaceholder')"
                class="font-mono"
                size="sm"
                type="text"
              />
            </InboundFormField>

            <InboundFormField class="sm:col-span-6" label="PublicKey">
              <Input
                v-model="form.realityPublicKey"
                :placeholder="t('agents.modals.inboundEditor.autoGeneratePlaceholder')"
                class="font-mono"
                size="sm"
                type="text"
              />
            </InboundFormField>

            <InboundFormField class="sm:col-span-8" label="ShortIds">
              <template #label-extra>
                <button
                  class="font-medium text-fg-muted hover:text-fg underline-offset-2 hover:underline transition-colors"
                  type="button"
                  @click="emit('generate-random-short-id')"
                >
                  {{ t('agents.modals.inboundEditor.randomBtn') }}
                </button>
              </template>
              <Input
                v-model="form.realityShortIds"
                :placeholder="t('agents.modals.inboundEditor.autoGenerateCommaPlaceholder')"
                class="font-mono"
                size="sm"
                type="text"
              />
            </InboundFormField>

            <InboundFormField class="sm:col-span-4" label="SpiderX">
              <Input v-model="form.realitySpiderX" class="font-mono" size="sm" type="text" />
            </InboundFormField>
          </div>
        </div>

        <!-- Progressive Disclosure: Advanced Validation, Debug & Post-Quantum (ML-DSA-65) -->
        <div class="rounded-md border border-line bg-inset/25 overflow-hidden">
          <button
            class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left hover:bg-hover/40 transition-colors"
            type="button"
            @click="showRealityExpert = !showRealityExpert"
          >
            <div class="flex items-center gap-2 min-w-0">
              <span class="text-xs font-medium text-fg-muted truncate">{{
                t('agents.modals.inboundEditor.realityExpertDrawerTitle')
              }}</span>
              <Badge v-if="realityExpertCustomCount > 0" size="2xs" variant="muted">
                {{ t('agents.modals.inboundEditor.customizedCountBadge', { count: realityExpertCustomCount }) }}
              </Badge>
            </div>
            <ChevronDown
              :class="showRealityExpert ? 'rotate-180' : ''"
              class="h-3.5 w-3.5 shrink-0 text-fg-muted transition-transform"
            />
          </button>

          <div
            v-if="showRealityExpert"
            class="border-t border-line-subtle p-3 grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3"
          >
            <InboundFormField :label="t('agents.modals.inboundEditor.realityMaxTimeDiffLabel')" class="sm:col-span-4">
              <div class="relative flex items-center">
                <Input
                  v-model.number="form.realityMaxTimeDiff"
                  class="pr-9 font-mono"
                  min="0"
                  size="sm"
                  type="number"
                />
                <span class="pointer-events-none absolute right-2.5 font-mono text-[11px] text-fg-muted">
                  {{ t('agents.modals.inboundEditor.unitMs') }}
                </span>
              </div>
            </InboundFormField>

            <InboundFormField :label="t('agents.modals.inboundEditor.realityMinClientVerLabel')" class="sm:col-span-4">
              <Input v-model="form.realityMinClientVer" class="font-mono" placeholder="1.8.0" size="sm" type="text" />
            </InboundFormField>

            <InboundFormField :label="t('agents.modals.inboundEditor.realityMaxClientVerLabel')" class="sm:col-span-4">
              <Input v-model="form.realityMaxClientVer" class="font-mono" placeholder="25.10.0" size="sm" type="text" />
            </InboundFormField>

            <InboundFormField :label="t('agents.modals.inboundEditor.realityXverLabel')" class="sm:col-span-4">
              <Input v-model.number="form.realityXver" class="font-mono" max="2" min="0" size="sm" type="number" />
            </InboundFormField>

            <div class="sm:col-span-8 flex flex-col justify-end">
              <label class="setting-switch-card cursor-pointer select-none">
                <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.showHandshakeLog') }}</span>
                <Switch v-model="form.realityShow" />
              </label>
            </div>

            <InboundFormField class="sm:col-span-6" label="ML-DSA-65 Seed">
              <Input
                v-model="form.realityMldsa65Seed"
                :placeholder="t('agents.modals.inboundEditor.mldsa65SeedPlaceholder')"
                class="font-mono"
                size="sm"
                type="text"
              />
            </InboundFormField>

            <InboundFormField class="sm:col-span-6" label="ML-DSA-65 Verify">
              <Input
                v-model="form.realityMldsa65Verify"
                :placeholder="t('agents.modals.inboundEditor.mldsa65VerifyPlaceholder')"
                class="font-mono"
                size="sm"
                type="text"
              />
            </InboundFormField>
          </div>
        </div>
      </div>
    </template>

    <!-- ==================== NONE MODE ==================== -->
    <div v-else class="rounded-md border border-line-subtle bg-inset/30 px-3 py-2.5 text-xs text-fg-muted">
      {{ t('agents.modals.inboundEditor.securityDisabledNote') }}
    </div>
  </div>
</template>
