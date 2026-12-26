<script lang="ts" setup>
import { useI18n } from '@/i18n/index.js';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import HostTelemetryBar from './HostTelemetryBar.vue';
import HostNetDiagCard from './HostNetDiagCard.vue';
import HostOverviewCard from './HostOverviewCard.vue';
import type { InboundSpec, OutboundSpec, RoutingProfileSpec, WorkerInfo } from './types.js';

defineProps<{
  worker: WorkerInfo | null;
  loading: boolean;
  commandBusy: boolean;
  hideIp: boolean;
  inbounds: InboundSpec[];
  outbounds: OutboundSpec[];
  routingProfiles: RoutingProfileSpec[];
}>();

const emit = defineEmits<{
  delete: [];
  logs: [];
  preview: [];
  reconnect: [];
  restart: [action: 'restart_xray' | 'restart_singbox'];
  'retry-sync': [];
  upgrade: [];
  'edit-dial': [];
  'quick-bind-dns': [];
  'ddns-synced': [];
  flash: [message: string, isError?: boolean];
  'refresh-overview': [];
  'update:outbounds': [outbounds: OutboundSpec[]];
  'manage-inbounds': [workerId: string];
  'deploy-template': [workerId: string];
  'manage-outbounds': [];
  'manage-routing': [];
}>();

const { t } = useI18n();
</script>

<template>
  <main class="w-full space-y-4">
    <TabSkeleton
      v-if="loading"
      :label="t('agents.hub.loadingCluster')"
      data-testid="agent-hub-loading"
      variant="overview"
    />

    <div v-else-if="!worker" class="bezel-card">
      <div class="bezel-card-inner p-8 text-center text-xs text-fg-muted">
        {{ t('agents.hub.emptyWorkersPrefix') }}<code class="px-1 py-0.5 rounded-sm bg-hover">mihub-worker</code
        >{{ t('agents.hub.emptyWorkersSuffix') }}
      </div>
    </div>

    <template v-else>
      <HostTelemetryBar
        :command-busy="commandBusy"
        :hide-ip="hideIp"
        :worker="worker"
        @ddns-synced="emit('ddns-synced')"
        @delete="emit('delete')"
        @edit-dial="emit('edit-dial')"
        @flash="(msg, isErr) => emit('flash', msg, isErr)"
        @logs="emit('logs')"
        @preview="emit('preview')"
        @quick-bind-dns="emit('quick-bind-dns')"
        @reconnect="emit('reconnect')"
        @restart="(action) => emit('restart', action)"
        @retry-sync="emit('retry-sync')"
        @upgrade="emit('upgrade')"
      />

      <HostNetDiagCard :worker="worker" @flash="(msg, isErr) => emit('flash', msg, isErr)" />

      <HostOverviewCard
        :inbounds="inbounds"
        :outbounds="outbounds"
        :routing-profiles="routingProfiles"
        :worker="worker"
        @deploy-template="(workerId) => emit('deploy-template', workerId)"
        @flash="(msg, isErr) => emit('flash', msg, isErr)"
        @manage-inbounds="(workerId) => emit('manage-inbounds', workerId)"
        @manage-outbounds="emit('manage-outbounds')"
        @manage-routing="emit('manage-routing')"
        @preview-config="emit('preview')"
        @refresh="emit('refresh-overview')"
        @update:outbounds="(list) => emit('update:outbounds', list)"
      />
    </template>
  </main>
</template>
