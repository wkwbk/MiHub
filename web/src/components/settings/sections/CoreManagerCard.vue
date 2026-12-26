<script lang="ts" setup>
import { computed, onMounted, ref, watch } from 'vue';
import { Check, Cpu, Download, Loader2, RefreshCw, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import {
  activateProbeCore,
  fetchProbeCoreReleases,
  fetchProbeCores,
  installProbeCore,
  uninstallProbeCore,
} from '@/lib/agent-api.js';
import TabbedSettingCard, { type TabbedSettingCardTab } from '@/components/settings/TabbedSettingCard.vue';
import { Button } from '@/components/ui/button/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import type { ProbeCoreEntry, ProbeCoreRelease, ProbeCoresStatus } from '@/components/agents/types.js';

withDefaults(
  defineProps<{
    highlightedFocusId?: string;
  }>(),
  {
    highlightedFocusId: '',
  },
);

const emit = defineEmits<{
  changed: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const loading = ref(false);
const engines = ref<Record<string, ProbeCoreEntry>>({});

const activeTab = ref<'sing-box' | 'xray' | 'mihomo'>('sing-box');
const includePrerelease = ref(false);
const loadingReleases = ref<Record<string, boolean>>({});
const releaseError = ref<Record<string, string>>({});
const releasesByEngine = ref<Record<string, ProbeCoreRelease[]>>({});
const selectedVersion = ref<Record<string, string>>({});
const busyAction = ref('');

const engineTabs = computed<TabbedSettingCardTab[]>(() =>
  (['sing-box', 'xray', 'mihomo'] as const).map((eng) => ({
    value: eng,
    label: eng,
    enabled: Boolean(engines.value[eng]?.detected?.Path),
    testId: `core-manager-tab-${eng}`,
  })),
);

const currentEntry = computed<ProbeCoreEntry | null>(() => engines.value[activeTab.value] || null);
const currentReleases = computed<ProbeCoreRelease[]>(() =>
  (releasesByEngine.value[activeTab.value] || []).filter((r) => Boolean(r.tag?.trim())),
);

function formatCoreSource(source?: string): string {
  switch (source) {
    case 'managed':
      return t('agents.modals.coreManager.sourceManaged');
    case 'explicit':
      return t('agents.modals.coreManager.sourceExplicit');
    case 'bundled':
      return t('agents.modals.coreManager.sourceBundled');
    case 'data_dir':
      return t('agents.modals.coreManager.sourceDataDir');
    case 'path':
      return t('agents.modals.coreManager.sourcePath');
    default:
      return source || '';
  }
}

function applyStatusPayload(res: ProbeCoresStatus) {
  if (res.engines) {
    engines.value = res.engines;
  }
}

async function loadStatus(options: { silent?: boolean } = {}) {
  loading.value = true;
  try {
    const res = await fetchProbeCores<ProbeCoresStatus>();
    if (res.success) {
      applyStatusPayload(res);
    } else if (res.error && !options.silent) {
      emit('flash', res.error, true);
    }
  } catch (err) {
    if (!options.silent) {
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    loading.value = false;
  }
}

async function loadReleases(engine: string, refresh = false) {
  loadingReleases.value = { ...loadingReleases.value, [engine]: true };
  releaseError.value = { ...releaseError.value, [engine]: '' };
  try {
    const res = await fetchProbeCoreReleases<{
      success: boolean;
      releases?: ProbeCoreRelease[];
      error?: string;
    }>(engine, {
      prerelease: includePrerelease.value,
      refresh,
    });
    if (res.success && Array.isArray(res.releases)) {
      releasesByEngine.value = { ...releasesByEngine.value, [engine]: res.releases };
      if (!selectedVersion.value[engine] && res.releases.length > 0) {
        selectedVersion.value = { ...selectedVersion.value, [engine]: res.releases[0].tag };
      }
    } else if (res.error) {
      releaseError.value = { ...releaseError.value, [engine]: res.error };
      emit('flash', res.error, true);
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    releaseError.value = { ...releaseError.value, [engine]: msg };
    emit('flash', msg, true);
  } finally {
    loadingReleases.value = { ...loadingReleases.value, [engine]: false };
  }
}

async function handleInstall(engine: string) {
  const version = selectedVersion.value[engine];
  if (!version) return;
  busyAction.value = `install:${engine}`;
  try {
    const res = await installProbeCore<ProbeCoresStatus & { version?: string }>({
      engine,
      version,
      activate: true,
    });
    if (res.success) {
      applyStatusPayload(res);
      emit('flash', t('agents.modals.coreManager.installedDone', { engine, version }));
      emit('changed');
      await loadReleases(engine, false);
    } else if (res.error) {
      emit('flash', res.error, true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busyAction.value = '';
  }
}

async function handleActivate(engine: string, version: string) {
  busyAction.value = `activate:${engine}:${version}`;
  try {
    const res = await activateProbeCore<ProbeCoresStatus>({ engine, version });
    if (res.success) {
      applyStatusPayload(res);
      emit(
        'flash',
        version
          ? t('agents.modals.coreManager.activatedDone', { engine, version })
          : t('agents.modals.coreManager.resetDefaultDone', { engine }),
      );
      emit('changed');
    } else if (res.error) {
      emit('flash', res.error, true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busyAction.value = '';
  }
}

async function handleUninstall(engine: string, version: string) {
  busyAction.value = `uninstall:${engine}:${version}`;
  try {
    const res = await uninstallProbeCore<ProbeCoresStatus>({ engine, version });
    if (res.success) {
      applyStatusPayload(res);
      emit('flash', t('agents.modals.coreManager.uninstalledDone', { engine, version }));
      emit('changed');
      await loadReleases(engine, false);
    } else if (res.error) {
      emit('flash', res.error, true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    busyAction.value = '';
  }
}

onMounted(() => {
  void loadStatus({ silent: true });
});

watch(includePrerelease, () => {
  if (releasesByEngine.value[activeTab.value]) {
    void loadReleases(activeTab.value, false);
  }
});
</script>

<template>
  <TabbedSettingCard
    id="setting-cores"
    :class="highlightedFocusId === 'setting-cores' ? 'ring-1 ring-line-strong' : ''"
    :description="t('agents.modals.coreManager.subtitle')"
    :model-value="activeTab"
    :tabs="engineTabs"
    :title="t('agents.modals.coreManager.title')"
    data-testid="core-manager-card"
    tabs-test-id="core-manager-tabs"
    @update:model-value="activeTab = String($event) as 'sing-box' | 'xray' | 'mihomo'"
  >
    <template #icon>
      <Cpu class="h-4 w-4" />
    </template>
    <template #actions>
      <Button :disabled="loading" size="xs" type="button" variant="secondary" @click="loadStatus()">
        <RefreshCw :class="loading ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
        {{ t('agents.modals.coreManager.refresh') }}
      </Button>
    </template>

    <!-- Initial Loading -->
    <div v-if="loading && !currentEntry" class="flex items-center justify-center gap-2 p-8 text-xs text-fg-muted">
      <Loader2 class="h-4 w-4 animate-spin" />
      <span>{{ t('common.loading') }}</span>
    </div>

    <!-- Active Engine Details (flat sections without nested card borders) -->
    <div v-else-if="currentEntry" class="bezel-sections">
      <!-- Summary -->
      <div class="space-y-1.5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-sm font-medium text-fg">
            {{ t('agents.modals.coreManager.currentVersionLabel') }}
          </span>
          <div class="flex flex-wrap items-center gap-1.5">
            <span
              v-if="currentEntry.detected?.Version"
              class="inline-flex items-center rounded-sm border border-line bg-inset/60 px-2 py-0.5 font-mono text-xs text-fg"
            >
              {{ currentEntry.detected.Version }}
            </span>
            <span
              v-else-if="!currentEntry.detected?.Path"
              class="inline-flex items-center rounded-sm border border-line bg-inset/60 px-2 py-0.5 text-xs text-fg-muted"
            >
              {{ t('agents.modals.coreManager.notDetected') }}
            </span>
            <span
              v-if="currentEntry.detected?.Source"
              class="inline-flex items-center rounded-sm border border-line bg-inset/40 px-2 py-0.5 text-xs text-fg-muted"
            >
              {{ formatCoreSource(currentEntry.detected.Source) }}
            </span>
            <Button
              v-if="currentEntry.activeVersion"
              :disabled="Boolean(busyAction)"
              size="xs"
              type="button"
              variant="secondary"
              @click="handleActivate(currentEntry.engine, '')"
            >
              {{ t('agents.modals.coreManager.useDefault') }}
            </Button>
          </div>
        </div>
        <div v-if="currentEntry.detected?.Path" class="font-mono text-xs text-fg-muted break-all">
          {{ t('agents.modals.coreManager.pathLabel', { path: currentEntry.detected.Path }) }}
        </div>
      </div>

      <!-- Installed Versions -->
      <div class="space-y-2.5">
        <div class="text-sm font-medium text-fg">
          {{ t('agents.modals.coreManager.installedVersions', { count: currentEntry.installedVersions.length }) }}
        </div>
        <p v-if="currentEntry.installedVersions.length === 0" class="text-xs text-fg-subtle">
          {{ t('agents.modals.coreManager.noInstalled') }}
        </p>
        <div v-else class="divide-y divide-line-subtle">
          <div
            v-for="ver in currentEntry.installedVersions"
            :key="ver"
            class="flex items-center justify-between gap-2 py-2 first:pt-0 last:pb-0"
          >
            <div class="flex items-center gap-2 font-mono">
              <span class="text-xs font-medium text-fg">{{ ver }}</span>
              <span
                v-if="currentEntry.activeVersion === ver"
                class="inline-flex items-center gap-1 rounded-sm border border-status-success-border bg-status-success-bg px-1.5 py-0.5 text-[11px] font-medium text-status-success"
              >
                <Check class="h-3 w-3" />
                {{ t('agents.modals.coreManager.activeTag') }}
              </span>
            </div>
            <div class="flex items-center gap-1.5">
              <Button
                v-if="currentEntry.activeVersion !== ver"
                :disabled="Boolean(busyAction)"
                size="sm"
                type="button"
                variant="secondary"
                @click="handleActivate(currentEntry.engine, ver)"
              >
                {{ t('agents.modals.coreManager.activateBtn') }}
              </Button>
              <Button
                :disabled="Boolean(busyAction)"
                size="sm"
                type="button"
                variant="ghost"
                @click="handleUninstall(currentEntry.engine, ver)"
              >
                <Trash2 class="h-3.5 w-3.5 text-status-danger" />
                {{ t('agents.modals.coreManager.uninstallBtn') }}
              </Button>
            </div>
          </div>
        </div>
      </div>

      <!-- Remote Download -->
      <div class="space-y-3">
        <div class="flex items-center justify-between gap-3">
          <span class="text-sm font-medium text-fg">{{ t('agents.modals.coreManager.remoteTitle') }}</span>
          <label class="inline-flex items-center gap-2 cursor-pointer text-xs text-fg-muted shrink-0">
            <span>{{ t('agents.modals.coreManager.includePrerelease') }}</span>
            <Switch v-model="includePrerelease" />
          </label>
        </div>

        <div v-if="currentReleases.length === 0" class="flex">
          <Button
            :disabled="loadingReleases[currentEntry.engine]"
            class="w-full sm:w-auto"
            type="button"
            variant="secondary"
            @click="loadReleases(currentEntry.engine, true)"
          >
            <RefreshCw :class="loadingReleases[currentEntry.engine] ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
            {{ t('agents.modals.coreManager.loadReleases') }}
          </Button>
        </div>

        <div v-else class="flex flex-col sm:flex-row items-stretch sm:items-center gap-2">
          <div class="flex items-center gap-2 sm:flex-1 min-w-0">
            <div class="flex-1 min-w-0">
              <Select
                :model-value="selectedVersion[currentEntry.engine] || ''"
                @update:model-value="
                  (val) => {
                    selectedVersion = { ...selectedVersion, [currentEntry!.engine]: String(val) };
                  }
                "
              >
                <SelectTrigger>
                  <SelectValue :placeholder="t('agents.modals.coreManager.loadReleases')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="rel in currentReleases" :key="rel.tag" :value="rel.tag">
                    {{ rel.tag }}{{ rel.prerelease ? ' (pre)' : ''
                    }}{{ rel.installed ? ` (${t('agents.modals.coreManager.installedTag')})` : '' }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <Button
              :aria-label="t('agents.modals.coreManager.loadReleases')"
              :disabled="loadingReleases[currentEntry.engine]"
              :title="t('agents.modals.coreManager.loadReleases')"
              class="shrink-0"
              size="icon"
              type="button"
              variant="secondary"
              @click="loadReleases(currentEntry.engine, true)"
            >
              <RefreshCw :class="loadingReleases[currentEntry.engine] ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
            </Button>
          </div>
          <Button
            :disabled="!selectedVersion[currentEntry.engine] || Boolean(busyAction)"
            class="shrink-0"
            type="button"
            variant="default"
            @click="handleInstall(currentEntry.engine)"
          >
            <Loader2 v-if="busyAction === `install:${currentEntry.engine}`" class="h-3.5 w-3.5 animate-spin" />
            <Download v-else class="h-3.5 w-3.5" />
            {{
              busyAction === `install:${currentEntry.engine}`
                ? t('agents.modals.coreManager.installing')
                : t('agents.modals.coreManager.installActivateBtn')
            }}
          </Button>
        </div>
        <p v-if="releaseError[currentEntry.engine]" class="text-xs text-status-danger">
          {{ releaseError[currentEntry.engine] }}
        </p>
      </div>
    </div>
  </TabbedSettingCard>
</template>
