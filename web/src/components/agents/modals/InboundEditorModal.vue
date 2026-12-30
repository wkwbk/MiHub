<script lang="ts" setup>
import { computed, onScopeDispose, ref } from 'vue';
import { Check, Copy, Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSection,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { normalizeTagList } from '@/utils/tags.js';
import RealityScannerModal from './RealityScannerModal.vue';
import InboundBasicTab from './inbound-editor/InboundBasicTab.vue';
import InboundSecurityTab from './inbound-editor/InboundSecurityTab.vue';
import InboundSniffingAdvancedTab from './inbound-editor/InboundSniffingAdvancedTab.vue';
import InboundTransportTab from './inbound-editor/InboundTransportTab.vue';
import { useInboundEditorForm } from './inbound-editor/useInboundEditorForm.js';
import type { InboundModalTab, InboundSpec, WorkerInfo } from '../types.js';

const DEFAULT_TAG_SUGGESTIONS = ['high-speed', 'udp', 'streaming', 'direct', 'cdn'];

const props = defineProps<{
  show: boolean;
  editingInbound: InboundSpec | null;
  cloningInbound?: InboundSpec | null;
  workers: WorkerInfo[];
  inbounds?: InboundSpec[];
  defaultWorkerId: string;
  inboundsCount: number;
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [inboundId: string | undefined, message: string];
  'refresh-workers': [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const copiedJson = ref(false);
let copyResetTimer: ReturnType<typeof setTimeout> | null = null;

function clearCopyTimer() {
  if (copyResetTimer !== null) {
    clearTimeout(copyResetTimer);
    copyResetTimer = null;
  }
}

onScopeDispose(clearCopyTimer);

const {
  activeModalTab,
  selectedPreset,
  savingInbound,
  generatingKeys,
  generatingWgKeys,
  generatingVlessEnc,
  selectedTlsCertDomain,
  issueCertDomain,
  issueCertEmail,
  issueCertKeyType,
  issuingCert,
  showScannerModal,
  scanningReality,
  realityScanResult,
  form,
  availableCores,
  availableProtocols,
  currentCap,
  currentTransportDesc,
  transportSchemaValues,
  allowedNetworkOptions,
  allowedSecurityOptions,
  presetOptions,
  modalTabs,
  workerOptions,
  formWorker,
  workerCoreStatusMap,
  formWorkerCertOptions,
  relayTargetOptions,
  previewPayloadJson,
  selectCore,
  selectProtocol,
  updateProtocolSchemaField,
  updateTransportSchemaField,
  toggleSniffDest,
  handleTlsCertSelect,
  issueWorkerCert,
  generateRealityKeys,
  generateRandomShortId,
  generateWireguardKeys,
  generateVlessEncryptionKeys,
  addWireguardPeer,
  scanSingleRealityTarget,
  applyPickedRealityTarget,
  handlePresetChange,
  submitInbound,
} = useInboundEditorForm(props, {
  onClose: () => emit('update:show', false),
  onSaved: (inboundId, message) => emit('saved', inboundId, message),
  onRefreshWorkers: () => emit('refresh-workers'),
  onFlash: (message, isError) => emit('flash', message, isError),
});

const tagSuggestions = computed(() => {
  const fromExisting = (props.inbounds || []).flatMap((ib) => (Array.isArray(ib.tags) ? ib.tags : []));
  return normalizeTagList([...fromExisting, ...DEFAULT_TAG_SUGGESTIONS]);
});

const needsTlsCertAttention = computed(() => {
  if (!currentCap.value.canSecurity || form.security !== 'tls') return false;
  if (currentCap.value.supportsSelfSignedTls && form.tlsAllowInsecure) return false;
  if (selectedTlsCertDomain.value) return false;
  if (form.tlsCertMode === 'content') {
    return !form.tlsCertPem.trim() || !form.tlsKeyPem.trim();
  }
  return !form.tlsCertFile.trim() || !form.tlsKeyFile.trim();
});

const hasAdvancedOverrides = computed(() =>
  Boolean(
    form.totalGBInput > 0 ||
    form.expiryLocal ||
    form.shareHost.trim() ||
    form.sharePort > 0 ||
    form.relayTargetWorkerId ||
    form.sockopt.enabled ||
    form.rawStreamPatchText.trim(),
  ),
);

async function copyPreviewJson() {
  const ok = await copyTextToClipboard(previewPayloadJson.value);
  if (ok) {
    copiedJson.value = true;
    clearCopyTimer();
    copyResetTimer = setTimeout(() => {
      copiedJson.value = false;
      copyResetTimer = null;
    }, 1500);
  } else {
    emit('flash', t('notices.copyFailed'), true);
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <DialogTitle class="truncate">
              {{
                editingInbound
                  ? t('agents.modals.inboundEditor.editTitle')
                  : cloningInbound
                    ? t('agents.modals.inboundEditor.cloneTitle', { remark: cloningInbound.remark })
                    : t('agents.modals.inboundEditor.createTitle')
              }}
            </DialogTitle>
            <p class="mt-0.5 text-xs text-fg-muted">
              {{ t('agents.modals.inboundEditor.subtitle') }}
            </p>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogSubheader>
        <Tabs
          :model-value="activeModalTab"
          @update:model-value="
            (val) => {
              activeModalTab = val as InboundModalTab;
            }
          "
        >
          <TabsList class="flex w-full" variant="modal">
            <TabsTrigger v-for="tab in modalTabs" :key="tab.id" :value="tab.id" variant="modal">
              <span class="truncate">{{ tab.label }}</span>
              <span
                v-if="tab.id === 'network' && needsTlsCertAttention"
                :title="t('agents.modals.inboundEditor.tabNetworkCertWarnTip')"
                aria-hidden="true"
                class="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-500"
              />
              <span
                v-else-if="tab.id === 'advanced' && hasAdvancedOverrides"
                :title="t('agents.modals.inboundEditor.tabAdvancedCustomizedTip')"
                aria-hidden="true"
                class="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"
              />
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </DialogSubheader>

      <DialogBody flush>
        <div class="bezel-sections text-xs">
          <InboundBasicTab
            v-if="activeModalTab === 'basic'"
            :available-cores="availableCores"
            :available-protocols="availableProtocols"
            :current-cap="currentCap"
            :form="form"
            :generating-keys="generatingKeys"
            :generating-wg-keys="generatingWgKeys"
            :preset-options="presetOptions"
            :selected-preset="selectedPreset"
            :tag-suggestions="tagSuggestions"
            :worker-core-status-map="workerCoreStatusMap"
            :worker-options="workerOptions"
            @select-core="selectCore"
            @select-protocol="selectProtocol"
            @select-preset="handlePresetChange"
            @update-protocol-field="updateProtocolSchemaField"
            @generate-wg-keys="generateWireguardKeys"
            @add-wg-peer="addWireguardPeer"
          />

          <template v-else-if="activeModalTab === 'network' && (currentCap.canTransport || currentCap.canSecurity)">
            <DialogSection
              v-if="currentCap.canTransport"
              :title="t('agents.modals.inboundEditor.transportSectionTitle')"
            >
              <InboundTransportTab
                :allowed-network-options="allowedNetworkOptions"
                :form="form"
                :generating-vless-enc="generatingVlessEnc"
                :transport-desc="currentTransportDesc"
                :transport-schema-values="transportSchemaValues"
                @update-schema-field="updateTransportSchemaField"
                @generate-vless-enc-keys="generateVlessEncryptionKeys"
              />
            </DialogSection>

            <DialogSection v-if="currentCap.canSecurity" :title="t('agents.modals.inboundEditor.securitySectionTitle')">
              <InboundSecurityTab
                v-model:issue-cert-domain="issueCertDomain"
                v-model:issue-cert-email="issueCertEmail"
                v-model:issue-cert-key-type="issueCertKeyType"
                :allowed-security-options="allowedSecurityOptions"
                :form="form"
                :form-worker="formWorker"
                :form-worker-cert-options="formWorkerCertOptions"
                :generating-keys="generatingKeys"
                :issuing-cert="issuingCert"
                :reality-scan-result="realityScanResult"
                :scanning-reality="scanningReality"
                :selected-tls-cert-domain="selectedTlsCertDomain"
                :supports-self-signed-tls="currentCap.supportsSelfSignedTls"
                :supports-sni-mux="currentCap.supportsSniMux"
                @select-tls-cert="handleTlsCertSelect"
                @issue-worker-cert="issueWorkerCert"
                @scan-reality-target="scanSingleRealityTarget"
                @open-reality-scanner="showScannerModal = true"
                @generate-reality-keys="generateRealityKeys"
                @generate-random-short-id="generateRandomShortId"
              />
            </DialogSection>
          </template>

          <InboundSniffingAdvancedTab
            v-else-if="activeModalTab === 'advanced'"
            :cap="currentCap"
            :form="form"
            :generating-vless-enc="generatingVlessEnc"
            :relay-target-options="relayTargetOptions"
            @toggle-sniff-dest="toggleSniffDest"
            @generate-vless-enc-keys="generateVlessEncryptionKeys"
          />

          <!-- Dedicated Tab 4: Live Dispatched JSON Payload Preview (inset code well, single outer scrollbar) -->
          <DialogSection
            v-else-if="activeModalTab === 'preview'"
            :title="t('agents.modals.inboundEditor.payloadJsonPreviewTitle')"
          >
            <template #actions>
              <Button size="xs" type="button" variant="secondary" @click="copyPreviewJson">
                <Check v-if="copiedJson" class="h-3.5 w-3.5 shrink-0 text-status-success" />
                <Copy v-else class="h-3.5 w-3.5 shrink-0" />
                <span class="leading-none">{{
                  copiedJson ? t('notices.copied') : t('agents.modals.inboundEditor.copyJson')
                }}</span>
              </Button>
            </template>

            <div class="bezel-well overflow-x-auto">
              <pre class="p-3.5 font-mono text-xs leading-relaxed text-fg whitespace-pre select-text">{{
                previewPayloadJson
              }}</pre>
            </div>
          </DialogSection>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.inboundEditor.cancel') }}
        </Button>
        <Button :disabled="savingInbound" type="button" variant="default" @click="submitInbound">
          <Loader2 v-if="savingInbound" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{
            savingInbound
              ? t('agents.modals.inboundEditor.savingAndDispatching')
              : t('agents.modals.inboundEditor.saveAndSync')
          }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <RealityScannerModal
    :mldsa65-enabled="Boolean(form.realityMldsa65Seed.trim() || form.realityMldsa65Verify.trim())"
    :show="showScannerModal"
    :worker-id="form.workerId"
    @flash="(m, e) => emit('flash', m, e)"
    @pick="applyPickedRealityTarget"
    @update:show="
      (v) => {
        showScannerModal = v;
      }
    "
  />
</template>
