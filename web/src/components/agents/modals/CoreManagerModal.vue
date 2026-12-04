<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { Check, Cpu, Download, Loader2, RefreshCw, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import {
  activateProbeCore,
  fetchProbeCoreReleases,
  fetchProbeCores,
  installProbeCore,
  uninstallProbeCore,
  updateProbeCoreSettings,
} from '@/lib/agent-api.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import type { ProbeCoreEntry, ProbeCoreRelease, ProbeCoresStatus } from '../types.js';

const props = defineProps<{
  show: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  changed: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const loading = ref(false);
const savingSettings = ref(false);
const engines = ref<Record<string, ProbeCoreEntry>>({});
const githubProxy = ref('');
const githubTokenInput = ref('');
const hasGithubToken = ref(false);
const envGithubToken = ref(false);

const activeTab = ref<'sing-box' | 'xray'>('sing-box');
const includePrerelease = ref(false);
const loadingReleases = ref<Record<string, boolean>>({});
const releasesByEngine = ref<Record<string, ProbeCoreRelease[]>>({});
const selectedVersion = ref<Record<string, string>>({});
const busyAction = ref('');

const currentEntry = computed<ProbeCoreEntry | null>(() => engines.value[activeTab.value] || null);
const currentReleases = computed<ProbeCoreRelease[]>(() => releasesByEngine.value[activeTab.value] || []);

function applyStatusPayload(res: ProbeCoresStatus) {
  if (res.engines) {
    engines.value = res.engines;
  }
  githubProxy.value = res.githubProxy || '';
  hasGithubToken.value = Boolean(res.hasGithubToken);
  envGithubToken.value = Boolean(res.envGithubToken);
}

async function loadStatus() {
  loading.value = true;
  try {
    const res = await fetchProbeCores<ProbeCoresStatus>();
    if (res.success) {
      applyStatusPayload(res);
    } else if (res.error) {
      emit('flash', res.error, true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    loading.value = false;
  }
}

async function loadReleases(engine: string, refresh = false) {
  loadingReleases.value = { ...loadingReleases.value, [engine]: true };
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
      emit('flash', res.error, true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    loadingReleases.value = { ...loadingReleases.value, [engine]: false };
  }
}

async function handleSaveSettings(clearToken = false) {
  savingSettings.value = true;
  try {
    const res = await updateProbeCoreSettings<ProbeCoresStatus>({
      githubProxy: githubProxy.value,
      githubToken: clearToken ? undefined : githubTokenInput.value || undefined,
      clearToken,
    });
    if (res.success) {
      applyStatusPayload(res);
      githubTokenInput.value = '';
      emit('flash', t('agents.modals.coreManager.savedSettings'));
    } else if (res.error) {
      emit('flash', res.error, true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingSettings.value = false;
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

watch(
  () => props.show,
  (open) => {
    if (open) {
      void loadStatus();
    }
  },
);

watch(includePrerelease, () => {
  if (releasesByEngine.value[activeTab.value]) {
    void loadReleases(activeTab.value, false);
  }
});
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="3xl">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div>
            <DialogTitle class="flex items-center gap-2">
              <Cpu class="h-4 w-4 text-fg-muted" />
              {{ t('agents.modals.coreManager.title') }}
            </DialogTitle>
            <p class="mt-1 text-xs text-fg-muted">{{ t('agents.modals.coreManager.subtitle') }}</p>
          </div>
          <Button type="button" size="sm" variant="secondary" :disabled="loading" @click="loadStatus">
            <RefreshCw class="h-3.5 w-3.5" :class="loading ? 'animate-spin' : ''" />
            {{ t('agents.modals.coreManager.refresh') }}
          </Button>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5 space-y-4 text-xs">
        <!-- Engine Switcher -->
        <div class="flex items-center gap-2 border-b border-line pb-3">
          <button
            v-for="eng in (['sing-box', 'xray'] as const)"
            :key="eng"
            type="button"
            class="inline-flex items-center gap-2 rounded-md border px-3 py-1.5 text-xs font-medium transition-colors"
            :class="
              activeTab === eng
                ? 'border-line-strong bg-active text-fg'
                : 'border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg'
            "
            @click="activeTab = eng"
          >
            <span class="font-mono">{{ eng }}</span>
            <span
              class="h-1.5 w-1.5 rounded-full"
              :class="engines[eng]?.detected?.Path ? 'bg-emerald-500' : 'bg-fg-subtle'"
            />
          </button>
        </div>

        <!-- Active Engine Summary -->
        <div v-if="currentEntry" class="modal-section-card rounded-md p-3.5 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="space-y-1 min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <span class="font-mono font-semibold text-sm text-fg">{{ currentEntry.engine }}</span>
                <span class="text-[11px] text-fg-muted font-mono">{{ currentEntry.repo }}</span>
                <span
                  v-if="currentEntry.detected?.Version"
                  class="px-1.5 py-0.5 rounded border border-line-strong bg-active font-mono text-[11px] text-fg"
                >
                  {{ currentEntry.detected.Version }}
                </span>
                <span
                  v-else-if="!currentEntry.detected?.Path"
                  class="px-1.5 py-0.5 rounded border border-line bg-inset text-[11px] text-fg-muted"
                >
                  {{ t('agents.modals.coreManager.notDetected') }}
                </span>
              </div>
              <div v-if="currentEntry.detected?.Path" class="text-[11px] text-fg-muted font-mono break-all">
                <span>{{ t('agents.modals.coreManager.sourceLabel', { source: currentEntry.detected.Source }) }}</span>
                <span class="mx-1.5">·</span>
                <span>{{ t('agents.modals.coreManager.pathLabel', { path: currentEntry.detected.Path }) }}</span>
              </div>
            </div>
            <Button
              v-if="currentEntry.activeVersion"
              type="button"
              size="sm"
              variant="secondary"
              :disabled="Boolean(busyAction)"
              @click="handleActivate(currentEntry.engine, '')"
            >
              {{ t('agents.modals.coreManager.useDefault') }}
            </Button>
          </div>

          <!-- Installed Versions -->
          <div class="space-y-1.5 pt-2 border-t border-line">
            <div class="font-medium text-fg">
              {{ t('agents.modals.coreManager.installedVersions', { count: currentEntry.installedVersions.length }) }}
            </div>
            <div v-if="currentEntry.installedVersions.length === 0" class="text-fg-muted">
              {{ t('agents.modals.coreManager.noInstalled') }}
            </div>
            <div v-else class="space-y-1.5">
              <div
                v-for="ver in currentEntry.installedVersions"
                :key="ver"
                class="flex items-center justify-between gap-2 rounded border border-line bg-surface px-3 py-1.5"
              >
                <div class="flex items-center gap-2 font-mono">
                  <span class="text-fg">{{ ver }}</span>
                  <span
                    v-if="currentEntry.activeVersion === ver"
                    class="inline-flex items-center gap-1 rounded border border-emerald-500/40 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-600 dark:text-emerald-400"
                  >
                    <Check class="h-3 w-3" />
                    {{ t('agents.modals.coreManager.activeTag') }}
                  </span>
                </div>
                <div class="flex items-center gap-1.5">
                  <Button
                    v-if="currentEntry.activeVersion !== ver"
                    type="button"
                    size="sm"
                    variant="secondary"
                    :disabled="Boolean(busyAction)"
                    @click="handleActivate(currentEntry.engine, ver)"
                  >
                    {{ t('agents.modals.coreManager.activateBtn') }}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    :disabled="Boolean(busyAction)"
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
          <div class="space-y-2 pt-2 border-t border-line">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-medium text-fg">{{ t('agents.modals.coreManager.remoteTitle') }}</span>
              <div class="flex items-center gap-3">
                <label class="inline-flex items-center gap-2 cursor-pointer text-fg-muted">
                  <Switch v-model="includePrerelease" />
                  <span>{{ t('agents.modals.coreManager.includePrerelease') }}</span>
                </label>
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  :disabled="loadingReleases[currentEntry.engine]"
                  @click="loadReleases(currentEntry.engine, true)"
                >
                  <RefreshCw class="h-3.5 w-3.5" :class="loadingReleases[currentEntry.engine] ? 'animate-spin' : ''" />
                  {{ t('agents.modals.coreManager.loadReleases') }}
                </Button>
              </div>
            </div>

            <div class="flex flex-col sm:flex-row items-stretch sm:items-center gap-2">
              <div class="flex-1 min-w-0">
                <Select
                  :model-value="selectedVersion[currentEntry.engine] || ''"
                  :disabled="currentReleases.length === 0"
                  @update:model-value="(val) => { selectedVersion = { ...selectedVersion, [currentEntry!.engine]: String(val) }; }"
                >
                  <SelectTrigger size="sm">
                    <SelectValue :placeholder="t('agents.modals.coreManager.loadReleases')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="rel in currentReleases" :key="rel.tag" :value="rel.tag">
                      {{ rel.tag }}{{ rel.prerelease ? ' (pre)' : '' }}{{ rel.installed ? ' ✓' : '' }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <Button
                type="button"
                size="sm"
                :disabled="!selectedVersion[currentEntry.engine] || Boolean(busyAction)"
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
          </div>
        </div>

        <!-- GitHub API & Proxy Settings -->
        <div class="modal-section-card rounded-md p-3.5 space-y-3">
          <div class="font-medium text-fg">{{ t('agents.modals.coreManager.settingsTitle') }}</div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div class="space-y-1">
              <label class="text-[11px] text-fg-muted block">
                {{ t('agents.modals.coreManager.githubProxyLabel') }}
              </label>
              <Input
                v-model="githubProxy"
                :placeholder="t('agents.modals.coreManager.githubProxyPlaceholder')"
                class="h-8 text-xs font-mono"
              />
            </div>
            <div class="space-y-1">
              <label class="text-[11px] text-fg-muted block">
                {{ t('agents.modals.coreManager.githubTokenLabel') }}
              </label>
              <Input
                v-model="githubTokenInput"
                type="password"
                autocomplete="off"
                :placeholder="
                  hasGithubToken
                    ? t('agents.modals.coreManager.githubTokenSavedPlaceholder')
                    : t('agents.modals.coreManager.githubTokenPlaceholder')
                "
                class="h-8 text-xs font-mono"
              />
            </div>
          </div>
          <p v-if="envGithubToken && !hasGithubToken" class="text-[11px] text-fg-muted">
            {{ t('agents.modals.coreManager.envTokenHint') }}
          </p>
          <div class="flex flex-wrap items-center justify-end gap-2">
            <Button
              v-if="hasGithubToken"
              type="button"
              size="sm"
              variant="secondary"
              :disabled="savingSettings"
              @click="handleSaveSettings(true)"
            >
              {{ t('agents.modals.coreManager.clearToken') }}
            </Button>
            <Button
              type="button"
              size="sm"
              :disabled="savingSettings"
              @click="handleSaveSettings(false)"
            >
              <Loader2 v-if="savingSettings" class="h-3.5 w-3.5 animate-spin" />
              {{ t('agents.modals.coreManager.saveSettings') }}
            </Button>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.coreManager.close') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
