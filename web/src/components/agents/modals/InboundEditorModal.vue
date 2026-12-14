<script lang="ts" setup>
import { Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import RealityScannerModal from './RealityScannerModal.vue';
import InboundBasicTab from './inbound-editor/InboundBasicTab.vue';
import InboundSecurityTab from './inbound-editor/InboundSecurityTab.vue';
import InboundSniffingAdvancedTab from './inbound-editor/InboundSniffingAdvancedTab.vue';
import InboundTransportTab from './inbound-editor/InboundTransportTab.vue';
import { NONE_SENTINEL, useInboundEditorForm } from './inbound-editor/useInboundEditorForm.js';
import type { InboundModalTab, InboundSpec, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  editingInbound: InboundSpec | null;
  cloningInbound?: InboundSpec | null;
  workers: WorkerInfo[];
  defaultWorkerId: string;
  inboundsCount: number;
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [inboundId: string | undefined, message: string];
  'refresh-workers': [];
  'open-cloudflare-certs': [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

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
  showJsonPreview,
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
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <DialogTitle>
              {{
                editingInbound
                  ? t('agents.modals.inboundEditor.editTitle')
                  : cloningInbound
                    ? t('agents.modals.inboundEditor.cloneTitle', { remark: cloningInbound.remark })
                    : t('agents.modals.inboundEditor.createTitle')
              }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              {{ t('agents.modals.inboundEditor.subtitle') }}
            </p>
          </div>
          <div class="w-full sm:w-56 sm:shrink-0">
            <Select
              :disabled="generatingKeys"
              :model-value="selectedPreset || NONE_SENTINEL"
              @update:model-value="(val) => handlePresetChange(val === NONE_SENTINEL ? '' : String(val ?? ''))"
            >
              <SelectTrigger :aria-label="t('agents.modals.inboundEditor.presetAria')" size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in presetOptions"
                  :key="opt.value || NONE_SENTINEL"
                  :value="opt.value || NONE_SENTINEL"
                >
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overflow-x-hidden overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <Tabs
            :model-value="activeModalTab"
            @update:model-value="
              (val) => {
                activeModalTab = val as InboundModalTab;
              }
            "
          >
            <TabsList variant="modal">
              <TabsTrigger v-for="tab in modalTabs" :key="tab.id" :value="tab.id" variant="modal">
                {{ tab.label }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <InboundBasicTab
            v-if="activeModalTab === 'basic'"
            :available-cores="availableCores"
            :available-protocols="availableProtocols"
            :current-cap="currentCap"
            :form="form"
            :generating-wg-keys="generatingWgKeys"
            :worker-core-status-map="workerCoreStatusMap"
            :worker-options="workerOptions"
            @select-core="selectCore"
            @select-protocol="selectProtocol"
            @update-protocol-field="updateProtocolSchemaField"
            @generate-wg-keys="generateWireguardKeys"
            @add-wg-peer="addWireguardPeer"
          />

          <div
            v-else-if="activeModalTab === 'network' && (currentCap.canTransport || currentCap.canSecurity)"
            class="space-y-4"
          >
            <div v-if="currentCap.canTransport" class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
              <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
                {{ t('agents.modals.inboundEditor.transportSectionTitle') }}
              </div>
              <InboundTransportTab
                :allowed-network-options="allowedNetworkOptions"
                :form="form"
                :generating-vless-enc="generatingVlessEnc"
                :transport-desc="currentTransportDesc"
                :transport-schema-values="transportSchemaValues"
                @update-schema-field="updateTransportSchemaField"
                @generate-vless-enc-keys="generateVlessEncryptionKeys"
              />
            </div>

            <div v-if="currentCap.canSecurity" class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
              <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
                {{ t('agents.modals.inboundEditor.securitySectionTitle') }}
              </div>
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
                @open-cloudflare-certs="emit('open-cloudflare-certs')"
                @scan-reality-target="scanSingleRealityTarget"
                @open-reality-scanner="showScannerModal = true"
                @generate-reality-keys="generateRealityKeys"
                @generate-random-short-id="generateRandomShortId"
              />
            </div>
          </div>

          <InboundSniffingAdvancedTab
            v-else-if="activeModalTab === 'advanced'"
            :cap="currentCap"
            :form="form"
            :generating-vless-enc="generatingVlessEnc"
            :preview-payload-json="previewPayloadJson"
            :relay-target-options="relayTargetOptions"
            :show-json-preview="showJsonPreview"
            @toggle-sniff-dest="toggleSniffDest"
            @update:show-json-preview="showJsonPreview = $event"
            @generate-vless-enc-keys="generateVlessEncryptionKeys"
          />
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.inboundEditor.cancel') }}
        </Button>
        <Button :disabled="savingInbound" type="button" variant="primary" @click="submitInbound">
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
