<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { KCP_HEADER_OPTIONS, XHTTP_MODE_OPTIONS } from '../../constants.js';
import type { TransportDescriptor } from '../../types.js';
import DynamicSchemaFields from './DynamicSchemaFields.vue';
import type { InboundEditorFormState } from './useInboundEditorForm.js';

const props = defineProps<{
  form: InboundEditorFormState;
  allowedNetworkOptions: Array<{ value: string; label: string }>;
  transportDesc?: TransportDescriptor | null;
  transportSchemaValues?: Record<string, unknown>;
  generatingVlessEnc?: boolean;
}>();

const emit = defineEmits<{
  'update-schema-field': [key: string, value: unknown];
  'generate-vless-enc-keys': [];
}>();

const { t } = useI18n();

const xdriveNeedsVlessEnc = computed(() => {
  if (props.form.protocol !== 'vless' || props.form.network !== 'xdrive') return false;
  const dec = (props.form.decryption || '').trim().toLowerCase();
  const enc = (props.form.encryption || '').trim().toLowerCase();
  return !dec || dec === 'none' || !enc || enc === 'none';
});
</script>

<template>
  <div class="space-y-3">
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.transportProtocolLabel') }}</span>
      <Select
        :model-value="form.network"
        @update:model-value="
          (val) => {
            form.network = String(val) as typeof form.network;
          }
        "
      >
        <SelectTrigger size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="opt in allowedNetworkOptions" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <!-- Declarative Transport Guide & Client Support Badges (e.g. XDrive) -->
    <div
      v-if="transportDesc && (transportDesc.summary || transportDesc.guide || transportDesc.clientsSupported?.length)"
      class="rounded-md border border-sky-500/25 bg-sky-500/5 p-3 space-y-2"
      data-testid="transport-guide-banner"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span class="font-medium text-fg">{{ transportDesc.label }}</span>
        <div v-if="transportDesc.clientsSupported?.length" class="flex flex-wrap gap-1">
          <Badge
            v-for="client in transportDesc.clientsSupported"
            :key="client"
            class="font-mono"
            size="2xs"
            variant="info"
          >
            {{ client }}
          </Badge>
        </div>
      </div>
      <p v-if="transportDesc.summary" class="text-[11px] text-fg-muted leading-relaxed">
        {{ transportDesc.summary }}
      </p>
      <p v-if="transportDesc.guide" class="text-[11px] text-fg leading-relaxed border-t border-sky-500/15 pt-1.5">
        {{ transportDesc.guide }}
      </p>
    </div>

    <!-- XDrive requires VLESS Encryption (decryption/encryption != none) -->
    <div
      v-if="form.protocol === 'vless' && form.network === 'xdrive'"
      :class="
        xdriveNeedsVlessEnc
          ? 'border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-200'
          : 'border-emerald-500/30 bg-emerald-500/5 text-emerald-800 dark:text-emerald-200'
      "
      class="rounded-md border p-2.5 flex flex-wrap items-center justify-between gap-2"
      data-testid="xdrive-vless-enc-banner"
    >
      <span class="text-[11px] leading-relaxed">
        {{
          xdriveNeedsVlessEnc
            ? t('agents.modals.inboundEditor.xdriveVlessEncMissing')
            : t('agents.modals.inboundEditor.xdriveVlessEncReady')
        }}
      </span>
      <button
        :class="
          xdriveNeedsVlessEnc
            ? 'border-amber-500/50 bg-amber-500/15 hover:bg-amber-500/25 text-amber-900 dark:text-amber-100'
            : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg'
        "
        :disabled="generatingVlessEnc"
        class="inline-flex h-7 px-2.5 items-center rounded-md border text-xs font-medium transition-colors disabled:opacity-50"
        data-testid="xdrive-generate-vless-enc-btn"
        type="button"
        @click="emit('generate-vless-enc-keys')"
      >
        {{
          generatingVlessEnc
            ? t('agents.modals.inboundEditor.generatingKeys')
            : xdriveNeedsVlessEnc
              ? t('agents.modals.inboundEditor.generateVlessEncKeypair')
              : t('agents.modals.inboundEditor.regenerateVlessEncKeypair')
        }}
      </button>
    </div>

    <!-- Declarative Schema-Driven Transport Fields (zero bespoke Vue pages for new transports) -->
    <DynamicSchemaFields
      v-if="transportDesc?.fields?.length"
      :key="form.network"
      :fields="transportDesc.fields"
      :values="transportSchemaValues || {}"
      @update-value="(key, val) => emit('update-schema-field', key, val)"
    />

    <template v-else-if="form.network === 'tcp'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">ProxyProtocol</span>
        <Switch v-model="form.tcpAcceptProxyProtocol" aria-label="acceptProxyProtocol" />
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tcpHttpHeaderLabel') }}</span>
        <Switch v-model="form.tcpHttpHeader" :aria-label="t('agents.modals.inboundEditor.tcpHttpHeaderAria')" />
      </div>
      <template v-if="form.tcpHttpHeader">
        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.reqPathLabel') }}</span>
          <input
            v-model="form.tcpHttpPath"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            placeholder="/,/api"
            type="text"
          />
        </label>
        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.reqHostLabel') }}</span>
          <input
            v-model="form.tcpHttpHost"
            :placeholder="t('agents.modals.inboundEditor.reqHostPlaceholder')"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
        </label>
      </template>
    </template>

    <template v-else-if="form.network === 'kcp'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.kcpHeaderLabel') }}</span>
        <Select v-model="form.kcpHeaderType">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in KCP_HEADER_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.kcpSeedLabel') }}</span>
        <input
          v-model="form.kcpSeed"
          :placeholder="t('agents.modals.inboundEditor.kcpSeedPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">MTU</span>
          <input
            v-model.number="form.kcpMtu"
            class="w-full h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="number"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">TTI (ms)</span>
          <input
            v-model.number="form.kcpTti"
            class="w-full h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="number"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.kcpUplinkMbps') }}</span>
          <input
            v-model.number="form.kcpUplinkCapacity"
            class="w-full h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="number"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.kcpDownlinkMbps') }}</span>
          <input
            v-model.number="form.kcpDownlinkCapacity"
            class="w-full h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="number"
          />
        </label>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.kcpBbrLabel') }}</span>
        <Switch v-model="form.kcpCongestion" />
      </div>
    </template>

    <template v-else-if="form.network === 'ws'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">WS Path</span>
        <input
          v-model="form.wsPath"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">WS Host</span>
        <input
          v-model="form.wsHost"
          :placeholder="t('agents.modals.inboundEditor.optionalPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
          type="text"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.proxyProtoHeartbeatLabel') }}</span>
        <div class="flex flex-wrap items-center gap-3">
          <Switch v-model="form.wsAcceptProxyProtocol" />
          <span class="text-fg-muted">heartbeatPeriod(s):</span>
          <input
            v-model.number="form.wsHeartbeatPeriod"
            class="w-24 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            type="number"
          />
        </div>
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right pt-1.5">{{
          t('agents.modals.inboundEditor.customHeadersLabel')
        }}</span>
        <Textarea
          v-model="form.wsHeadersText"
          :placeholder="t('agents.modals.inboundEditor.customHeadersPlaceholder')"
          class="py-1.5 text-xs font-mono"
          rows="2"
        />
      </label>
    </template>

    <template v-else-if="form.network === 'grpc'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">ServiceName</span>
        <input
          v-model="form.grpcServiceName"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Authority</span>
        <input
          v-model="form.grpcAuthority"
          :placeholder="t('agents.modals.inboundEditor.grpcAuthorityPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.grpcMultiTimeoutLabel') }}</span>
        <div class="flex flex-wrap items-center gap-3">
          <Switch v-model="form.grpcMultiMode" />
          <input
            v-model.number="form.grpcIdleTimeout"
            class="w-24 h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            placeholder="idle(s)"
            type="number"
          />
          <input
            v-model.number="form.grpcHealthCheckTimeout"
            class="w-24 h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            placeholder="health(s)"
            type="number"
          />
        </div>
      </div>
    </template>

    <template v-else-if="form.network === 'xhttp'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">XHTTP Path</span>
        <input
          v-model="form.xhttpPath"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">XHTTP Host</span>
        <input
          v-model="form.xhttpHost"
          :placeholder="t('agents.modals.inboundEditor.optionalPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
          type="text"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">XHTTP Mode</span>
        <Select v-model="form.xhttpMode">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in XHTTP_MODE_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">scMaxEachPostBytes</span>
          <input
            v-model="form.xhttpScMaxEachPostBytes"
            :placeholder="t('agents.modals.inboundEditor.xhttpScMaxPlaceholder')"
            class="w-full h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">scMinPostsIntervalMs</span>
          <input
            v-model="form.xhttpScMinPostsIntervalMs"
            :placeholder="t('agents.modals.inboundEditor.xhttpScMinPlaceholder')"
            class="w-full h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
        </label>
        <label class="flex flex-col gap-1.5">
          <span class="text-[11px] text-fg-muted">xPaddingBytes</span>
          <input
            v-model="form.xhttpPaddingBytes"
            :placeholder="t('agents.modals.inboundEditor.xhttpPaddingPlaceholder')"
            class="w-full h-8 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
        </label>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">noGRPCHeader</span>
        <Switch v-model="form.xhttpNoGrpcHeader" />
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right pt-1.5">{{
          t('agents.modals.inboundEditor.customHeadersLabel')
        }}</span>
        <Textarea
          v-model="form.xhttpHeadersText"
          :placeholder="t('agents.modals.inboundEditor.customHeadersPlaceholder')"
          class="py-1.5 text-xs font-mono"
          rows="2"
        />
      </label>
    </template>

    <template v-else-if="form.network === 'httpupgrade'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Path</span>
        <input
          v-model="form.httpupgradePath"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Host</span>
        <input
          v-model="form.httpupgradeHost"
          :placeholder="t('agents.modals.inboundEditor.httpupgradeHostPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
          type="text"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">ProxyProtocol</span>
        <Switch v-model="form.httpupgradeAcceptProxyProtocol" />
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right pt-1.5">{{
          t('agents.modals.inboundEditor.customHeadersLabel')
        }}</span>
        <Textarea
          v-model="form.httpupgradeHeadersText"
          :placeholder="t('agents.modals.inboundEditor.customHeadersPlaceholder')"
          class="py-1.5 text-xs font-mono"
          rows="2"
        />
      </label>
    </template>
  </div>
</template>
