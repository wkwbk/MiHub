<script lang="ts" setup>
import { computed, ref } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { Compass, Copy, GitFork, Pencil, Plus, Route, Search, Sparkles, Trash2 } from '@lucide/vue';
import { deleteAgentRoutingProfile, saveAgentRoutingProfile, toggleAgentRoutingProfile } from '@/lib/agent-api.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import MoreActionsMenu from '@/components/shared/MoreActionsMenu.vue';
import { DEFAULT_PROBE_URL } from '@/core/domain/default-settings.js';
import BalancersPanel from './BalancersPanel.vue';
import RouteTesterPanel from './RouteTesterPanel.vue';
import type { BalancerSpec, InboundSpec, ObservatoryConfig, RoutingProfileSpec, WorkerInfo } from './types.js';

const props = defineProps<{
  profiles: RoutingProfileSpec[];
  workers: WorkerInfo[];
  inbounds?: InboundSpec[];
  balancers?: BalancerSpec[];
  observatory?: ObservatoryConfig;
}>();

const emit = defineEmits<{
  create: [];
  edit: [profile: RoutingProfileSpec];
  clone: [profile: RoutingProfileSpec];
  'create-balancer': [];
  'edit-balancer': [balancer: BalancerSpec];
  refresh: [];
  flash: [message: string, isError?: boolean];
}>();

const subTab = ref<'profiles' | 'balancers' | 'tester'>('profiles');

function handleSubTabChange(val: string | number | undefined): void {
  const next = String(val ?? '');
  if (next === 'profiles' || next === 'balancers' || next === 'tester') {
    subTab.value = next;
  }
}

const { t } = useI18n();
const searchQuery = ref('');
const rulesModalProfileId = ref('');
const togglingId = ref('');
const presetBusy = ref(false);

const rulesModalProfile = computed(() => props.profiles.find((rp) => rp.id === rulesModalProfileId.value) || null);

const filteredProfiles = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  if (!q) return props.profiles;
  return props.profiles.filter((rp) => {
    const hay = `${rp.name} ${rp.description || ''}`.toLowerCase();
    return hay.includes(q);
  });
});

function workerNameById(id: string): string {
  return props.workers.find((w) => w.id === id)?.name || id;
}

function openRulesModal(rp: RoutingProfileSpec) {
  rulesModalProfileId.value = rp.id;
}

async function createFromPreset(preset: 'basic-guard' | 'ai-streaming' | 'block-cn') {
  presetBusy.value = true;
  try {
    const res = await saveAgentRoutingProfile<{
      success: boolean;
      profile?: RoutingProfileSpec;
      error?: string;
    }>(null, {
      preset,
      applyAllWorkers: true,
    });
    if (res.success) {
      emit('flash', t('agents.routing.presetCreated', { name: res.profile?.name || preset }));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.routing.presetCreateFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    presetBusy.value = false;
  }
}

async function toggleProfile(rp: RoutingProfileSpec) {
  togglingId.value = rp.id;
  try {
    const nextEnabled = !rp.enabled;
    const res = await toggleAgentRoutingProfile<{ success: boolean; error?: string }>(rp.id, nextEnabled);
    if (res.success) {
      emit(
        'flash',
        t('agents.routing.toggleSuccess', {
          name: rp.name,
          action: nextEnabled ? t('agents.routing.actionEnable') : t('agents.routing.actionDisable'),
        }),
      );
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.routing.toggleFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    togglingId.value = '';
  }
}

async function deleteProfile(rp: RoutingProfileSpec) {
  const confirmed = await confirmAction({
    title: t('agents.routing.deleteConfirmTitle'),
    message: t('agents.routing.deleteConfirmMessage', { name: rp.name }),
    confirmText: t('agents.routing.deleteProfile'),
    variant: 'danger',
  });
  if (!confirmed) return;
  try {
    const res = await deleteAgentRoutingProfile<{ success: boolean; error?: string }>(rp.id);
    if (res.success) {
      emit('flash', t('agents.routing.deleteSuccess', { name: rp.name }));
      emit('refresh');
    } else {
      emit('flash', res.error || t('agents.routing.deleteFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  }
}
</script>

<template>
  <div class="space-y-4 text-xs">
    <BalancersPanel
      v-if="subTab === 'balancers'"
      :balancers="balancers || []"
      :observatory="
        observatory || {
          enabled: false,
          probeUrl: DEFAULT_PROBE_URL,
          probeInterval: '1m',
          enableConcurrency: false,
        }
      "
      :workers="workers"
      @create="emit('create-balancer')"
      @edit="(b: BalancerSpec) => emit('edit-balancer', b)"
      @flash="(m: string, e?: boolean) => emit('flash', m, e)"
      @refresh="emit('refresh')"
    >
      <template #subtabs>
        <Tabs :model-value="subTab" @update:model-value="handleSubTabChange">
          <TabsList
            class="flex w-full sm:inline-flex sm:w-auto max-w-full items-center gap-1 overflow-x-auto no-scrollbar p-0.5"
            data-testid="routing-subtabs"
          >
            <TabsTrigger
              class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
              value="profiles"
            >
              <Route class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.routing.tabProfiles', { count: profiles.length }) }}
            </TabsTrigger>
            <TabsTrigger
              class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
              value="balancers"
            >
              <GitFork class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.routing.tabBalancers', { count: (balancers || []).length }) }}
            </TabsTrigger>
            <TabsTrigger
              class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
              value="tester"
            >
              <Compass class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.routing.tabTester') }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </template>
    </BalancersPanel>

    <RouteTesterPanel
      v-else-if="subTab === 'tester'"
      :inbounds="inbounds || []"
      :workers="workers"
      @flash="(m: string, e?: boolean) => emit('flash', m, e)"
    >
      <template #subtabs>
        <Tabs :model-value="subTab" @update:model-value="handleSubTabChange">
          <TabsList
            class="flex w-full sm:inline-flex sm:w-auto max-w-full items-center gap-1 overflow-x-auto no-scrollbar p-0.5"
            data-testid="routing-subtabs"
          >
            <TabsTrigger
              class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
              value="profiles"
            >
              <Route class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.routing.tabProfiles', { count: profiles.length }) }}
            </TabsTrigger>
            <TabsTrigger
              class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
              value="balancers"
            >
              <GitFork class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.routing.tabBalancers', { count: (balancers || []).length }) }}
            </TabsTrigger>
            <TabsTrigger
              class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
              value="tester"
            >
              <Compass class="h-3.5 w-3.5 shrink-0" />
              {{ t('agents.routing.tabTester') }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </template>
    </RouteTesterPanel>

    <template v-else>
      <!-- Top Sub-tab Switcher + Filter/Preset Card -->
      <div class="rounded-md border border-line bg-surface card-shadow p-3.5 sm:p-4 space-y-3">
        <!-- Sub-tab Switcher: Profiles | Balancers | Route Tester -->
        <div class="border-b border-line pb-3">
          <Tabs :model-value="subTab" @update:model-value="handleSubTabChange">
            <TabsList
              class="flex w-full sm:inline-flex sm:w-auto max-w-full items-center gap-1 overflow-x-auto no-scrollbar p-0.5"
              data-testid="routing-subtabs"
            >
              <TabsTrigger
                class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
                value="profiles"
              >
                <Route class="h-3.5 w-3.5 shrink-0" />
                {{ t('agents.routing.tabProfiles', { count: profiles.length }) }}
              </TabsTrigger>
              <TabsTrigger
                class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
                value="balancers"
              >
                <GitFork class="h-3.5 w-3.5 shrink-0" />
                {{ t('agents.routing.tabBalancers', { count: (balancers || []).length }) }}
              </TabsTrigger>
              <TabsTrigger
                class="min-h-0 h-7 px-3 py-0 whitespace-nowrap shrink-0 data-[state=active]:border-transparent data-[state=active]:bg-surface data-[state=active]:font-semibold data-[state=active]:shadow-xs"
                value="tester"
              >
                <Compass class="h-3.5 w-3.5 shrink-0" />
                {{ t('agents.routing.tabTester') }}
              </TabsTrigger>
            </TabsList>
          </Tabs>
        </div>

        <!-- Top Filter + Preset Bar -->
        <div class="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-2.5" data-testid="routing-toolbar">
          <div class="flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-2 lg:flex-1 lg:min-w-0">
            <div class="relative w-full sm:w-60">
              <Search
                class="h-3.5 w-3.5 text-fg-muted absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
              />
              <input
                v-model="searchQuery"
                :placeholder="t('agents.routing.searchPlaceholder')"
                class="w-full h-8 pl-8 pr-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                type="text"
              />
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <button
                :disabled="presetBusy"
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                type="button"
                @click="createFromPreset('basic-guard')"
              >
                <Sparkles class="h-3.5 w-3.5" />
                {{ t('agents.routing.presetBasicGuard') }}
              </button>
              <button
                :disabled="presetBusy"
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                type="button"
                @click="createFromPreset('ai-streaming')"
              >
                {{ t('agents.routing.presetAiStreaming') }}
              </button>
              <button
                :disabled="presetBusy"
                class="inline-flex h-8 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50"
                type="button"
                @click="createFromPreset('block-cn')"
              >
                {{ t('agents.routing.presetBlockCn') }}
              </button>
            </div>
          </div>

          <button
            class="inline-flex h-8 px-3 w-full sm:w-auto lg:shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
            type="button"
            @click="emit('create')"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.routing.createProfile') }}
          </button>
        </div>
      </div>

      <!-- Empty State -->
      <div
        v-if="filteredProfiles.length === 0"
        class="py-12 px-4 flex flex-col items-center justify-center text-center gap-3 rounded-md border border-line bg-surface card-shadow"
      >
        <div class="h-10 w-10 rounded-full border border-line bg-inset flex items-center justify-center text-fg-muted">
          <Route class="h-5 w-5" />
        </div>
        <div class="space-y-1 max-w-md">
          <p class="text-sm font-medium text-fg">
            {{ profiles.length === 0 ? t('agents.routing.emptyNoProfiles') : t('agents.routing.emptyNoMatch') }}
          </p>
          <p class="text-xs text-fg-muted leading-relaxed">
            {{ t('agents.routing.emptyDesc') }}
          </p>
        </div>
        <button
          v-if="profiles.length === 0"
          class="inline-flex h-8 px-3.5 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors"
          type="button"
          @click="emit('create')"
        >
          <Plus class="h-3.5 w-3.5" />
          {{ t('agents.routing.createFirstProfile') }}
        </button>
      </div>

      <!-- Routing Profiles Table -->
      <div v-else class="rounded-md border border-line bg-surface card-shadow overflow-hidden">
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs border-collapse">
            <thead>
              <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                <th class="py-2.5 px-3 font-medium">{{ t('agents.routing.colName') }}</th>
                <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.routing.colRulesCount') }}</th>
                <th class="py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.routing.colPriority') }}</th>
                <th class="py-2.5 px-3 font-medium">{{ t('agents.routing.colWorkers') }}</th>
                <th class="w-16 py-2.5 px-3 font-medium whitespace-nowrap">{{ t('agents.routing.colEnabled') }}</th>
                <th class="py-2.5 px-3 font-medium text-right whitespace-nowrap">
                  {{ t('agents.routing.colActions') }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="rp in filteredProfiles"
                :key="rp.id"
                :class="rp.enabled ? '' : 'opacity-65'"
                class="border-b border-line/60 last:border-b-0 hover:bg-hover/40 transition-colors"
              >
                <td class="py-2.5 px-3 min-w-45">
                  <div class="flex flex-col gap-0.5">
                    <button
                      :title="t('agents.routing.viewRulesTip')"
                      class="font-semibold text-fg hover:underline text-left w-fit"
                      type="button"
                      @click="openRulesModal(rp)"
                    >
                      {{ rp.name }}
                    </button>
                    <span v-if="rp.description" class="text-[11px] text-fg-muted">
                      {{ rp.description }}
                    </span>
                  </div>
                </td>
                <td class="py-2.5 px-3 whitespace-nowrap">
                  <button
                    :title="t('agents.routing.viewRulesShortTip')"
                    class="inline-flex items-center px-2 py-0.5 rounded-md border border-line bg-inset/60 font-mono text-fg hover:border-line-strong hover:bg-hover transition-colors"
                    type="button"
                    @click="openRulesModal(rp)"
                  >
                    {{ t('agents.routing.rulesCountBadge', { count: (rp.rules || []).length }) }}
                  </button>
                </td>
                <td class="py-2.5 px-3 font-mono text-fg-muted whitespace-nowrap">
                  {{ rp.priority }}
                </td>
                <td class="py-2.5 px-3">
                  <span
                    v-if="rp.applyAllWorkers"
                    class="inline-flex items-center px-2 py-0.5 rounded-md border border-status-success-border bg-status-success-bg text-status-success text-[11px]"
                  >
                    {{ t('agents.routing.allWorkersCount', { count: workers.length }) }}
                  </span>
                  <div v-else-if="(rp.workerIds || []).length > 0" class="flex flex-wrap gap-1">
                    <span
                      v-for="wid in rp.workerIds || []"
                      :key="wid"
                      class="px-1.5 py-0.5 rounded border border-line bg-inset/60 text-fg text-[11px]"
                    >
                      {{ workerNameById(wid) }}
                    </span>
                  </div>
                  <span v-else class="text-fg-muted">{{ t('agents.routing.unmounted') }}</span>
                </td>
                <td class="py-2.5 px-3 whitespace-nowrap align-middle">
                  <div class="flex items-center h-7">
                    <Switch
                      :aria-label="t('agents.routing.toggleAria', { name: rp.name })"
                      :disabled="togglingId === rp.id"
                      :model-value="rp.enabled"
                      @update:model-value="toggleProfile(rp)"
                    />
                  </div>
                </td>
                <td class="py-2.5 px-3 text-right whitespace-nowrap">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
                      type="button"
                      @click="emit('edit', rp)"
                    >
                      <Pencil class="h-3 w-3" />
                      {{ t('agents.routing.edit') }}
                    </button>
                    <MoreActionsMenu
                      :aria-label="t('agents.routing.moreActionsAria', { name: rp.name })"
                      menu-width-class="w-40"
                      trigger-class="h-7 w-7 border-line"
                    >
                      <template #menu="{ close }">
                        <button
                          class="more-menu-item"
                          type="button"
                          @click="
                            close();
                            emit('clone', rp);
                          "
                        >
                          <Copy />
                          {{ t('agents.routing.cloneProfile') }}
                        </button>
                        <div class="more-menu-separator" />
                        <button
                          class="more-menu-item more-menu-item-destructive"
                          type="button"
                          @click="
                            close();
                            deleteProfile(rp);
                          "
                        >
                          <Trash2 />
                          {{ t('agents.routing.deleteProfile') }}
                        </button>
                      </template>
                    </MoreActionsMenu>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Routing Profile Rules Detail Modal -->
      <Dialog
        :open="Boolean(rulesModalProfile)"
        @update:open="
          (val) => {
            if (!val) rulesModalProfileId = '';
          }
        "
      >
        <DialogContent :aria-describedby="undefined" size="2xl">
          <DialogHeader>
            <div v-if="rulesModalProfile" class="flex flex-wrap items-center justify-between gap-2.5 pr-1">
              <div class="min-w-0">
                <div class="flex items-center gap-2 flex-wrap">
                  <DialogTitle class="truncate">{{ rulesModalProfile.name }}</DialogTitle>
                  <span
                    :class="
                      rulesModalProfile.enabled
                        ? 'bg-status-success-bg text-status-success border-status-success-border'
                        : 'bg-hover text-fg-muted border-line'
                    "
                    class="inline-flex items-center px-2 py-0.5 rounded-md border text-[11px]"
                  >
                    {{
                      rulesModalProfile.enabled ? t('agents.routing.statusEnabled') : t('agents.routing.statusDisabled')
                    }}
                  </span>
                </div>
                <p class="text-xs text-fg-muted mt-0.5">
                  {{
                    t('agents.routing.modalMetaSummary', {
                      priority: rulesModalProfile.priority,
                      count: (rulesModalProfile.rules || []).length,
                    })
                  }}
                  <span v-if="rulesModalProfile.description" class="ml-1.5">· {{ rulesModalProfile.description }}</span>
                </p>
              </div>
              <button
                class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                type="button"
                @click="
                  const target = rulesModalProfile;
                  rulesModalProfileId = '';
                  emit('edit', target);
                "
              >
                <Pencil class="h-3 w-3" />
                {{ t('agents.routing.editProfile') }}
              </button>
            </div>
            <DialogTitle v-else class="sr-only">{{ t('agents.routing.modalFallbackTitle') }}</DialogTitle>
          </DialogHeader>

          <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
            <div v-if="rulesModalProfile">
              <div
                v-if="(rulesModalProfile.rules || []).length === 0"
                class="modal-inset-surface rounded-md p-6 text-center space-y-2.5 text-xs text-fg-muted"
              >
                <p>{{ t('agents.routing.modalEmptyRules') }}</p>
              </div>
              <div v-else class="rounded-md border border-line bg-elevated-card overflow-hidden">
                <div class="overflow-x-auto">
                  <table class="w-full text-left text-xs border-collapse">
                    <thead>
                      <tr class="border-b border-line bg-inset/60 text-[11px] text-fg-muted">
                        <th class="py-2 px-3 font-medium">{{ t('agents.routing.modalColRemark') }}</th>
                        <th class="py-2 px-3 font-medium">{{ t('agents.routing.modalColCondition') }}</th>
                        <th class="py-2 px-3 font-medium">{{ t('agents.routing.modalColTarget') }}</th>
                        <th class="py-2 px-3 font-medium">{{ t('agents.routing.modalColStatus') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr
                        v-for="r in rulesModalProfile.rules || []"
                        :key="r.id"
                        class="border-b border-line/60 last:border-0 hover:bg-hover/40 transition-colors"
                      >
                        <td class="py-2 px-3 font-medium text-fg">{{ r.remark || r.id }}</td>
                        <td class="py-2 px-3 font-mono text-[11px] text-fg-muted space-x-1.5">
                          <span v-if="r.inboundTag?.length">in:[{{ r.inboundTag.join(',') }}]</span>
                          <span v-if="r.domain?.length">domain:[{{ r.domain.join(',') }}]</span>
                          <span v-if="r.ip?.length">ip:[{{ r.ip.join(',') }}]</span>
                          <span v-if="r.port">port:[{{ r.port }}]</span>
                          <span v-if="r.network">net:[{{ r.network }}]</span>
                          <span v-if="r.protocol?.length">proto:[{{ r.protocol.join(',') }}]</span>
                        </td>
                        <td class="py-2 px-3 font-mono font-medium text-fg">
                          {{ r.balancerTag ? `balancer:${r.balancerTag}` : r.outboundTag }}
                        </td>
                        <td class="py-2 px-3 whitespace-nowrap">
                          <span
                            :class="
                              r.enabled
                                ? 'bg-status-success-bg text-status-success border-status-success-border'
                                : 'bg-hover text-fg-muted border-line'
                            "
                            class="inline-flex items-center px-2 py-0.5 rounded-md border text-[11px]"
                          >
                            {{ r.enabled ? t('agents.routing.ruleEnabled') : t('agents.routing.ruleDisabled') }}
                          </span>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </div>
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="secondary" @click="rulesModalProfileId = ''"
              >{{ t('agents.routing.close') }}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </template>
  </div>
</template>
