<script setup lang="ts">
import { Loader2 } from '@lucide/vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import RealityScannerModal from './RealityScannerModal.vue';
import InboundBasicTab from './inbound-editor/InboundBasicTab.vue';
import InboundProtocolTab from './inbound-editor/InboundProtocolTab.vue';
import InboundSecurityTab from './inbound-editor/InboundSecurityTab.vue';
import InboundSniffingAdvancedTab from './inbound-editor/InboundSniffingAdvancedTab.vue';
import InboundTransportTab from './inbound-editor/InboundTransportTab.vue';
import {
  NONE_SENTINEL,
  PRESET_OPTIONS,
  useInboundEditorForm,
} from './inbound-editor/useInboundEditorForm.js';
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

const {
  activeModalTab,
  selectedPreset,
  savingInbound,
  generatingKeys,
  generatingWgKeys,
  selectedTlsCertDomain,
  issueCertDomain,
  issueCertEmail,
  issuingCert,
  showScannerModal,
  scanningReality,
  realityScanResult,
  showJsonPreview,
  form,
  currentCap,
  allowedSecurityOptions,
  modalTabs,
  workerOptions,
  formWorker,
  formWorkerCertOptions,
  relayTargetOptions,
  previewPayloadJson,
  toggleSniffDest,
  handleTlsCertSelect,
  issueWorkerCert,
  generateRealityKeys,
  generateRandomShortId,
  generateWireguardKeys,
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
                  ? '编辑入站'
                  : cloningInbound
                    ? `克隆入站（基于 ${cloningInbound.remark}）`
                    : '添加入站'
              }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              支持 11 种 Xray / sing-box 协议与完整流控安全参数，保存后自动下发
            </p>
          </div>
          <div class="w-full sm:w-48 sm:shrink-0">
            <Select
              :model-value="selectedPreset || NONE_SENTINEL"
              :disabled="generatingKeys"
              @update:model-value="(val) => handlePresetChange(val === NONE_SENTINEL ? '' : String(val ?? ''))"
            >
              <SelectTrigger aria-label="套用快捷预设" size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="opt in PRESET_OPTIONS"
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

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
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
            :form="form"
            :worker-options="workerOptions"
          />

          <InboundProtocolTab
            v-else-if="activeModalTab === 'protocol'"
            :form="form"
            :generating-wg-keys="generatingWgKeys"
            @generate-wg-keys="generateWireguardKeys"
            @add-wg-peer="addWireguardPeer"
          />

          <InboundTransportTab
            v-else-if="activeModalTab === 'transport' && currentCap.canTransport"
            :form="form"
          />

          <InboundSecurityTab
            v-else-if="activeModalTab === 'security' && currentCap.canSecurity"
            v-model:issue-cert-domain="issueCertDomain"
            v-model:issue-cert-email="issueCertEmail"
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
            @select-tls-cert="handleTlsCertSelect"
            @issue-worker-cert="issueWorkerCert"
            @open-cloudflare-certs="emit('open-cloudflare-certs')"
            @scan-reality-target="scanSingleRealityTarget"
            @open-reality-scanner="showScannerModal = true"
            @generate-reality-keys="generateRealityKeys"
            @generate-random-short-id="generateRandomShortId"
          />

          <InboundSniffingAdvancedTab
            v-else-if="activeModalTab === 'sniffing' && currentCap.canSniffing"
            :can-transport="currentCap.canTransport"
            :form="form"
            :preview-payload-json="previewPayloadJson"
            :relay-target-options="relayTargetOptions"
            :show-json-preview="showJsonPreview"
            tab="sniffing"
            @toggle-sniff-dest="toggleSniffDest"
            @update:show-json-preview="showJsonPreview = $event"
          />

          <InboundSniffingAdvancedTab
            v-else-if="activeModalTab === 'advanced'"
            :can-transport="currentCap.canTransport"
            :form="form"
            :preview-payload-json="previewPayloadJson"
            :relay-target-options="relayTargetOptions"
            :show-json-preview="showJsonPreview"
            tab="advanced"
            @toggle-sniff-dest="toggleSniffDest"
            @update:show-json-preview="showJsonPreview = $event"
          />
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">取消</Button>
        <Button :disabled="savingInbound" type="button" variant="primary" @click="submitInbound">
          <Loader2 v-if="savingInbound" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ savingInbound ? '保存并下发中...' : '保存并同步节点' }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>

  <RealityScannerModal
    :show="showScannerModal"
    :mldsa65-enabled="Boolean(form.realityMldsa65Seed.trim() || form.realityMldsa65Verify.trim())"
    @update:show="
      (v) => {
        showScannerModal = v;
      }
    "
    @pick="applyPickedRealityTarget"
    @flash="(m, e) => emit('flash', m, e)"
  />
</template>
