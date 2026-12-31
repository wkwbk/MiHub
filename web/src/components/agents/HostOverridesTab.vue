<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Network, Pencil, Plus, Trash2 } from '@lucide/vue';
import { Button } from '@/components/ui/button/index.js';
import EmptyState from '@/components/ui/EmptyState.vue';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { useI18n } from '@/i18n/index.js';
import { deleteAgentHost, toggleAgentHost } from '@/lib/agent-api.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import PanelHeaderCard from '@/components/shared/PanelHeaderCard.vue';
import TabSkeleton from '@/components/ui/TabSkeleton.vue';
import type { HostOverrideSpec, InboundSpec, WorkerInfo } from './types.js';

const props = defineProps<{
  hosts: HostOverrideSpec[];
  inbounds: InboundSpec[];
  workers: WorkerInfo[];
  loading?: boolean;
}>();

const emit = defineEmits<{
  create: [];
  edit: [host: HostOverrideSpec];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const searchQuery = ref('');
const togglingId = ref('');

function splitAddresses(raw: string): string[] {
  return String(raw || '')
    .split(/[\r\n,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function inboundLabel(id: string): string {
  const ib = props.inbounds.find((x) => x.id === id);
  if (!ib) return id;
  const wk = props.workers.find((w) => w.id === ib.workerId);
  return wk ? `${wk.name} · ${ib.remark}` : ib.remark;
}

const filteredHosts = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return props.hosts;
  return props.hosts.filter((h) => {
    const hay = `${h.remark} ${h.address} ${h.sni || ''} ${h.host || ''} ${(h.tags || []).join(' ')}`.toLowerCase();
    return hay.includes(q);
  });
});

async function toggleHost(h: HostOverrideSpec) {
  togglingId.value = h.id;
  try {
    const nextEnabled = !h.enabled;
    const res = await toggleAgentHost<{
      success: boolean;
      error?: string;
    }>(h.id, nextEnabled);
    if (res.success) {
      emit(
        'flash',
        t('agents.hosts.toggleSuccess', {
          remark: h.remark,
          action: nextEnabled ? t('agents.hosts.actionEnable') : t('agents.hosts.actionDisable'),
        }),
      );
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.hosts.toggleFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingId.value = '';
  }
}

async function deleteHost(h: HostOverrideSpec) {
  try {
    const res = await deleteAgentHost<{ success: boolean; error?: string }>(h.id);
    if (res.success) {
      emit('flash', t('agents.hosts.deleteSuccess', { remark: h.remark }));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.hosts.deleteFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <TabSkeleton v-if="loading" :label="t('common.loading')" data-testid="host-overrides-loading" variant="table" />

    <template v-else>
      <PanelHeaderCard :subtitle="t('agents.hosts.subtitle')" :title="t('agents.hosts.title')">
        <template #meta>
          <Badge class="px-2 font-mono" size="sm" variant="default">
            {{ hosts.length }}
          </Badge>
        </template>

        <template #actions>
          <Button size="sm" type="button" variant="default" @click="emit('create')">
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.hosts.createHost') }}
          </Button>
        </template>

        <template #tray>
          <div class="bezel-card-filter-tray">
            <SearchInput
              v-model="searchQuery"
              :clear-label="t('actions.clearSearch')"
              :count-text="`${filteredHosts.length}/${hosts.length}`"
              :placeholder="t('agents.hosts.searchPlaceholder')"
              class="w-full sm:w-64"
              size="sm"
            />
          </div>
        </template>
      </PanelHeaderCard>

      <div v-if="filteredHosts.length === 0" class="bezel-card">
        <div class="bezel-card-inner py-2">
          <EmptyState
            :description="t('agents.hosts.emptyDesc')"
            :hide-actions="hosts.length > 0"
            :title="hosts.length === 0 ? t('agents.hosts.emptyNoHosts') : t('agents.hosts.emptyNoMatch')"
          >
            <template #icon>
              <Network class="h-5 w-5" stroke-width="1.5" />
            </template>
            <template v-if="hosts.length === 0">
              <Button size="sm" type="button" variant="default" @click="emit('create')">
                <Plus class="h-3.5 w-3.5" />
                {{ t('agents.hosts.createFirstHost') }}
              </Button>
            </template>
          </EmptyState>
        </div>
      </div>

      <div v-else class="bezel-card overflow-hidden">
        <div class="bezel-card-inner overflow-hidden">
          <div class="overflow-x-auto">
            <table class="w-full text-left text-xs border-collapse">
              <thead>
                <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.hosts.colNameTags') }}</th>
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.hosts.colBoundInbounds') }}</th>
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.hosts.colExternalAddr') }}</th>
                  <th class="py-2.5 px-3 font-medium">{{ t('agents.hosts.colOverrides') }}</th>
                  <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.hosts.colEnabled') }}</th>
                  <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">
                    {{ t('agents.hosts.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="h in filteredHosts"
                  :key="h.id"
                  :class="h.enabled ? '' : 'opacity-65'"
                  class="border-b border-line-subtle last:border-b-0 hover:bg-hover/40 transition-colors"
                >
                  <td class="py-2.5 px-3 min-w-40">
                    <div class="font-semibold text-fg">{{ h.remark }}</div>
                    <div v-if="(h.tags || []).length > 0" class="flex flex-wrap gap-1 mt-1">
                      <Badge v-for="tag in h.tags || []" :key="tag" size="2xs" variant="muted">
                        {{ tag }}
                      </Badge>
                    </div>
                  </td>
                  <td class="py-2.5 px-3">
                    <div v-if="(h.inboundIds || []).length > 0" class="flex flex-wrap gap-1">
                      <span
                        v-for="ibId in h.inboundIds"
                        :key="ibId"
                        class="px-1.5 py-0.5 rounded-sm border border-line bg-inset/60 text-fg text-[11px]"
                      >
                        {{ inboundLabel(ibId) }}
                      </span>
                    </div>
                    <span v-else class="text-fg-muted">{{ t('agents.hosts.unboundInbound') }}</span>
                  </td>
                  <td class="py-2.5 px-3 font-mono text-[11px]">
                    <div class="text-fg">
                      {{ splitAddresses(h.address)[0] || '-' }}
                      <span v-if="h.port" class="text-fg-muted">:{{ h.port }}</span>
                      <Badge
                        v-if="splitAddresses(h.address).length > 1"
                        class="ml-1.5 bg-hover text-fg"
                        size="2xs"
                        variant="default"
                      >
                        {{ t('agents.hosts.addressCount', { count: splitAddresses(h.address).length }) }}
                      </Badge>
                    </div>
                  </td>
                  <td class="py-2.5 px-3 font-mono text-[11px] text-fg-muted space-x-1.5">
                    <span v-if="h.security && h.security !== 'same'">sec:{{ h.security }}</span>
                    <span v-if="h.sni">sni:{{ h.sni }}</span>
                    <span v-if="h.host">host:{{ h.host }}</span>
                    <span v-if="h.path">path:{{ h.path }}</span>
                    <span v-if="h.fingerprint">fp:{{ h.fingerprint }}</span>
                    <span v-if="!h.security && !h.sni && !h.host && !h.path && !h.fingerprint">-</span>
                  </td>
                  <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                    <div class="flex items-center h-7">
                      <Switch
                        :aria-label="t('agents.hosts.toggleAria', { remark: h.remark })"
                        :disabled="togglingId === h.id"
                        :model-value="h.enabled"
                        @update:model-value="toggleHost(h)"
                      />
                    </div>
                  </td>
                  <td class="py-2.5 px-3 text-right whitespace-nowrap space-x-1.5">
                    <button
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                      type="button"
                      @click="emit('edit', h)"
                    >
                      <Pencil class="h-3 w-3" />
                      {{ t('agents.hosts.edit') }}
                    </button>
                    <button
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors"
                      type="button"
                      @click="deleteHost(h)"
                    >
                      <Trash2 class="h-3 w-3" />
                      {{ t('agents.hosts.delete') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
