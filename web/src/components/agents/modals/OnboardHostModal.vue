<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { CheckCircle2, Copy, Loader2, Radio, RefreshCw } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { createAgentDialWorker, updateAgentWorker } from '@/lib/agent-api.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import type { AgentStreamStatus } from '@/composables/useAgentEventStream.js';
import type { WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  endpoint: string;
  hasToken: boolean;
  tempToken?: string;
  githubProxy?: string;
  editingWorker?: WorkerInfo | null;
  workers?: WorkerInfo[];
  streamStatus?: AgentStreamStatus;
  groups?: string[];
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [workerId?: string];
  'select-worker': [workerId: string];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const INSTALL_WORKER_SCRIPT_URL = 'https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub-worker.sh';

const onboardMode = ref<'pull' | 'dial'>('pull');
const dialTlsMode = ref<'self-signed' | 'acme' | 'proxy'>('self-signed');
const activeOutputTab = ref<'install' | 'args' | 'env'>('install');
const savingDial = ref(false);
const savingPull = ref(false);
const initialOnlineWorkerIds = ref<Set<string>>(new Set());

const onboardForm = reactive({
  name: '',
  region: '',
  group: '',
  tagsText: '',
  id: '',
  publicHost: '',
  githubProxy: '',
  proxyUrl: '',
  tlsInsecure: false,
  withSingbox: false,
});

const dialForm = reactive({
  name: '',
  region: '',
  group: '',
  tagsText: '',
  id: '',
  publicHost: '',
  dialEndpoint: '',
  token: '',
  dialProxy: '',
  dialInsecureTls: false,
  withSingbox: false,
});

function parseTagsInput(raw: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of raw.split(/[,，\s]+/)) {
    const clean = part.trim();
    if (!clean) continue;
    const key = clean.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(clean);
  }
  return out;
}

const isEditingWorker = computed(() => Boolean(props.editingWorker));
const isEditingDial = computed(() => props.editingWorker?.connectionMode === 'dial');
const isEditingPull = computed(() => Boolean(props.editingWorker && props.editingWorker.connectionMode !== 'dial'));

function randomHex(byteCount: number): string {
  const bytes = new Uint8Array(byteCount);
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i++) {
      bytes[i] = Math.floor(Math.random() * 256);
    }
  }
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

function inferDialTlsMode(wk: WorkerInfo): 'self-signed' | 'acme' | 'proxy' {
  if (wk.dialInsecureTls) return 'self-signed';
  try {
    const parsed = new URL((wk.dialEndpoint || '').replace(/^ws(s?):\/\//i, 'http$1://'));
    if (parsed.port && parsed.port !== '443' && parsed.port !== '80') {
      return 'acme';
    }
  } catch {
    // ignore invalid URL
  }
  return 'proxy';
}

function selectDialTlsMode(mode: 'self-signed' | 'acme' | 'proxy') {
  dialTlsMode.value = mode;
  dialForm.dialInsecureTls = mode === 'self-signed';
}

function resetForms() {
  if (props.editingWorker) {
    const wk = props.editingWorker;
    if (wk.connectionMode === 'dial') {
      onboardMode.value = 'dial';
      dialTlsMode.value = inferDialTlsMode(wk);
      dialForm.name = wk.name || '';
      dialForm.region = wk.region || '';
      dialForm.group = wk.group || '';
      dialForm.tagsText = Array.isArray(wk.tags) ? wk.tags.join(', ') : '';
      dialForm.id = wk.id || '';
      dialForm.publicHost = wk.publicHost || '';
      dialForm.dialEndpoint = wk.dialEndpoint || '';
      dialForm.token = '';
      dialForm.dialProxy = wk.dialProxy || '';
      dialForm.dialInsecureTls = Boolean(wk.dialInsecureTls);
      dialForm.withSingbox = Boolean(wk.singboxInstalled);
    } else {
      onboardMode.value = 'pull';
      onboardForm.name = wk.name || '';
      onboardForm.region = wk.region || '';
      onboardForm.group = wk.group || '';
      onboardForm.tagsText = Array.isArray(wk.tags) ? wk.tags.join(', ') : '';
      onboardForm.id = wk.id || '';
      onboardForm.publicHost = wk.publicHost || '';
      onboardForm.githubProxy = (props.githubProxy || '').trim();
      onboardForm.proxyUrl = '';
      onboardForm.tlsInsecure = false;
      onboardForm.withSingbox = Boolean(wk.singboxInstalled);
    }
  } else {
    initialOnlineWorkerIds.value = new Set(
      (props.workers || []).filter((w) => w.online).map((w) => w.id),
    );
    onboardMode.value = 'pull';
    onboardForm.name = '';
    onboardForm.region = '';
    onboardForm.group = '';
    onboardForm.tagsText = '';
    onboardForm.id = '';
    onboardForm.publicHost = '';
    onboardForm.githubProxy = (props.githubProxy || '').trim();
    onboardForm.proxyUrl = '';
    onboardForm.tlsInsecure = false;
    onboardForm.withSingbox = false;
    dialTlsMode.value = 'self-signed';
    dialForm.name = '';
    dialForm.region = '';
    dialForm.group = '';
    dialForm.tagsText = '';
    dialForm.id = '';
    dialForm.publicHost = '';
    dialForm.dialEndpoint = '';
    dialForm.token = '';
    dialForm.dialProxy = '';
    dialForm.dialInsecureTls = true;
    dialForm.withSingbox = false;
  }
}

const newlyOnlineWorker = computed<WorkerInfo | null>(() => {
  if (isEditingWorker.value || onboardMode.value !== 'pull') return null;
  const candidates = (props.workers || []).filter(
    (w) => w.online && !initialOnlineWorkerIds.value.has(w.id),
  );
  if (candidates.length === 0) return null;
  const targetId = onboardForm.id.trim().toLowerCase();
  const targetName = onboardForm.name.trim().toLowerCase();
  const targetHost = onboardForm.publicHost.trim().toLowerCase();
  const matched = candidates.find(
    (w) =>
      (targetId && w.id.toLowerCase() === targetId) ||
      (targetName && w.name.toLowerCase() === targetName) ||
      (targetHost && (w.publicHost || '').toLowerCase() === targetHost),
  );
  return matched || candidates[0];
});

watch(
  () => [props.show, props.editingWorker] as const,
  ([open]) => {
    if (open) {
      resetForms();
    }
  },
  { immediate: true },
);

function escapeDoubleQuoted(value: string): string {
  return value.replaceAll('\\', '\\\\').replaceAll('"', '\\"').replaceAll('$', '\\$').replaceAll('`', '\\`');
}

function generateRandomSecretPath() {
  const secretPath = `/ws/${randomHex(8)}`;
  const raw = dialForm.dialEndpoint.trim();
  if (!raw) {
    const host = dialForm.publicHost.trim() || 'node.example.com';
    const portSuffix = dialTlsMode.value === 'proxy' ? '' : ':18443';
    dialForm.dialEndpoint = `wss://${host}${portSuffix}${secretPath}`;
    return;
  }
  try {
    const normalized = raw.replace(/^ws(s?):\/\//i, 'http$1://');
    const parsed = new URL(normalized);
    const scheme = /^http:/i.test(raw) || /^ws:/i.test(raw) ? 'ws' : 'wss';
    dialForm.dialEndpoint = `${scheme}://${parsed.host}${secretPath}`;
  } catch {
    const portSuffix = dialTlsMode.value === 'proxy' ? '' : ':18443';
    dialForm.dialEndpoint = `wss://node.example.com${portSuffix}${secretPath}`;
  }
}

function generateRandomDialToken() {
  dialForm.token = randomHex(32);
}

const extractedDialWSPath = computed(() => {
  const raw = dialForm.dialEndpoint.trim();
  if (!raw) return '/ws';
  try {
    const parsed = new URL(raw.replace(/^ws(s?):\/\//i, 'http$1://'));
    return parsed.pathname && parsed.pathname !== '/' ? parsed.pathname : '/ws';
  } catch {
    return '/ws';
  }
});

const extractedDialPort = computed(() => {
  const raw = dialForm.dialEndpoint.trim();
  if (raw) {
    try {
      const parsed = new URL(raw.replace(/^ws(s?):\/\//i, 'http$1://'));
      if (parsed.port) return parsed.port;
    } catch {
      // ignore
    }
  }
  return '18443';
});

const extractedDialHost = computed(() => {
  const raw = dialForm.dialEndpoint.trim();
  if (raw) {
    try {
      const parsed = new URL(raw.replace(/^ws(s?):\/\//i, 'http$1://'));
      if (parsed.hostname) return parsed.hostname;
    } catch {
      // ignore
    }
  }
  return dialForm.publicHost.trim() || 'node.example.com';
});

const editingCustomDialToken = computed(() => Boolean(props.editingWorker?.hasToken) && !dialForm.token.trim());

const effectiveDialTokenSnippet = computed(() => {
  if (dialForm.token.trim()) return dialForm.token.trim();
  if (props.editingWorker?.hasToken) return '<CURRENT_NODE_TOKEN>';
  if ((props.tempToken || '').trim()) return (props.tempToken || '').trim();
  return '<YOUR_WORKER_TOKEN>';
});

function applyGitHubProxyPrefix(rawUrl: string, proxyPrefix: string): string {
  const cleanProxy = proxyPrefix.trim();
  if (!cleanProxy) return rawUrl;
  const normalized = cleanProxy.endsWith('/') ? cleanProxy : `${cleanProxy}/`;
  return `${normalized}${rawUrl}`;
}

const effectiveInstallScriptUrl = computed(() =>
  applyGitHubProxyPrefix(INSTALL_WORKER_SCRIPT_URL, onboardForm.githubProxy),
);

const onboardArgsSnippet = computed(() => {
  const master = escapeDoubleQuoted(props.endpoint.trim() || 'https://master.example.com');
  const token = escapeDoubleQuoted((props.tempToken || '').trim() || '<YOUR_WORKER_TOKEN>');
  const parts = [`--master "${master}"`, `--token "${token}"`];
  if (onboardForm.name.trim()) parts.push(`--name "${escapeDoubleQuoted(onboardForm.name.trim())}"`);
  if (onboardForm.region.trim()) parts.push(`--region "${escapeDoubleQuoted(onboardForm.region.trim())}"`);
  if (onboardForm.id.trim()) parts.push(`--id "${escapeDoubleQuoted(onboardForm.id.trim())}"`);
  if (onboardForm.publicHost.trim()) parts.push(`--public-host "${escapeDoubleQuoted(onboardForm.publicHost.trim())}"`);
  if (onboardForm.githubProxy.trim()) {
    parts.push(`--github-proxy "${escapeDoubleQuoted(onboardForm.githubProxy.trim())}"`);
  }
  if (onboardForm.proxyUrl.trim()) parts.push(`--proxy "${escapeDoubleQuoted(onboardForm.proxyUrl.trim())}"`);
  if (onboardForm.tlsInsecure) parts.push('--tls-insecure');
  if (onboardForm.withSingbox) parts.push('--with-singbox');
  return parts.join(' ');
});

const onboardInstallSnippet = computed(
  () => `curl -fsSL ${effectiveInstallScriptUrl.value} | sudo bash -s -- ${onboardArgsSnippet.value}`,
);

const onboardEnvSnippet = computed(() => {
  const lines = [
    `MIHUB_MASTER_URL=${props.endpoint.trim() || 'https://master.example.com'}`,
    `MIHUB_WORKER_TOKEN=${(props.tempToken || '').trim() || '<YOUR_WORKER_TOKEN>'}`,
    `MIHUB_WORKER_NAME=${onboardForm.name.trim() || 'JP-Edge-01'}`,
    `MIHUB_WORKER_REGION=${onboardForm.region.trim() || 'JP'}`,
  ];
  if (onboardForm.id.trim()) lines.push(`MIHUB_WORKER_ID=${onboardForm.id.trim()}`);
  if (onboardForm.publicHost.trim()) lines.push(`MIHUB_PUBLIC_HOST=${onboardForm.publicHost.trim()}`);
  if (onboardForm.githubProxy.trim()) lines.push(`MIHUB_GITHUB_PROXY=${onboardForm.githubProxy.trim()}`);
  if (onboardForm.proxyUrl.trim()) lines.push(`MIHUB_WORKER_PROXY=${onboardForm.proxyUrl.trim()}`);
  if (onboardForm.tlsInsecure) lines.push('MIHUB_WORKER_TLS_INSECURE=true');
  return lines.join('\n');
});

const dialArgsSnippet = computed(() => {
  const wsPath = escapeDoubleQuoted(extractedDialWSPath.value);
  const token = escapeDoubleQuoted(effectiveDialTokenSnippet.value);
  const listenAddr = dialTlsMode.value === 'proxy' ? '127.0.0.1:18443' : `0.0.0.0:${extractedDialPort.value}`;
  const parts = ['--mode listen', `--listen "${listenAddr}"`];
  if (dialTlsMode.value === 'self-signed') {
    parts.push('--tls-self-signed');
  } else if (dialTlsMode.value === 'acme') {
    parts.push(`--tls-domain "${escapeDoubleQuoted(extractedDialHost.value)}"`);
  }
  parts.push(`--ws-path "${wsPath}"`, `--token "${token}"`);
  if (dialForm.name.trim()) parts.push(`--name "${escapeDoubleQuoted(dialForm.name.trim())}"`);
  if (dialForm.region.trim()) parts.push(`--region "${escapeDoubleQuoted(dialForm.region.trim())}"`);
  if (dialForm.id.trim()) parts.push(`--id "${escapeDoubleQuoted(dialForm.id.trim())}"`);
  if (dialForm.publicHost.trim()) parts.push(`--public-host "${escapeDoubleQuoted(dialForm.publicHost.trim())}"`);
  if (dialForm.withSingbox) parts.push('--with-singbox');
  return parts.join(' ');
});

const dialInstallSnippet = computed(
  () => `curl -fsSL ${INSTALL_WORKER_SCRIPT_URL} | sudo bash -s -- ${dialArgsSnippet.value}`,
);

const dialEnvSnippet = computed(() => {
  const listenAddr = dialTlsMode.value === 'proxy' ? '127.0.0.1:18443' : `0.0.0.0:${extractedDialPort.value}`;
  const lines = [
    'MIHUB_WORKER_MODE=listen',
    `MIHUB_WORKER_LISTEN=${listenAddr}`,
    `MIHUB_WORKER_WS_PATH=${extractedDialWSPath.value}`,
    `MIHUB_WORKER_TOKEN=${effectiveDialTokenSnippet.value}`,
    `MIHUB_WORKER_NAME=${dialForm.name.trim() || 'US-Edge-01'}`,
    `MIHUB_WORKER_REGION=${dialForm.region.trim() || 'US'}`,
  ];
  if (dialTlsMode.value === 'self-signed') {
    lines.push('MIHUB_WORKER_TLS_SELF_SIGNED=true');
  } else if (dialTlsMode.value === 'acme') {
    lines.push(`MIHUB_WORKER_TLS_DOMAIN=${extractedDialHost.value}`);
  }
  if (dialForm.id.trim()) lines.push(`MIHUB_WORKER_ID=${dialForm.id.trim()}`);
  if (dialForm.publicHost.trim()) lines.push(`MIHUB_PUBLIC_HOST=${dialForm.publicHost.trim()}`);
  return lines.join('\n');
});

const activePullSnippet = computed(() =>
  activeOutputTab.value === 'install'
    ? onboardInstallSnippet.value
    : activeOutputTab.value === 'args'
      ? onboardArgsSnippet.value
      : onboardEnvSnippet.value,
);

const activeDialSnippet = computed(() =>
  activeOutputTab.value === 'install'
    ? dialInstallSnippet.value
    : activeOutputTab.value === 'args'
      ? dialArgsSnippet.value
      : dialEnvSnippet.value,
);

const dialTlsHint = computed(() =>
  dialTlsMode.value === 'self-signed'
    ? t('agents.modals.onboard.dialSelfSignedHint', { port: extractedDialPort.value })
    : dialTlsMode.value === 'acme'
      ? t('agents.modals.onboard.dialAcmeHint', { host: extractedDialHost.value, port: extractedDialPort.value })
      : t('agents.modals.onboard.dialReverseProxyHint', { path: extractedDialWSPath.value }),
);

async function copyCurrentSnippet() {
  const text = onboardMode.value === 'dial' ? activeDialSnippet.value : activePullSnippet.value;
  const ok = await copyTextToClipboard(text);
  emit('flash', ok ? t('agents.modals.onboard.copied') : t('agents.modals.onboard.copyFailed'), !ok);
}

async function savePullWorker() {
  if (!props.editingWorker) return;
  savingPull.value = true;
  try {
    const payload = {
      name: onboardForm.name.trim(),
      region: onboardForm.region.trim(),
      group: onboardForm.group.trim(),
      tags: parseTagsInput(onboardForm.tagsText),
      publicHost: onboardForm.publicHost.trim(),
    };
    const res = await updateAgentWorker<{ success: boolean; worker?: WorkerInfo; error?: string }>(
      props.editingWorker.id,
      payload,
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.onboard.pullSaveFailed'), true);
      return;
    }
    emit('flash', t('agents.modals.onboard.pullUpdated', { name: res.worker?.name || props.editingWorker.name }));
    emit('saved', res.worker?.id || props.editingWorker.id);
    emit('update:show', false);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingPull.value = false;
  }
}

async function saveDialWorker() {
  if (!dialForm.dialEndpoint.trim()) {
    emit('flash', t('agents.modals.onboard.dialEndpointRequired'), true);
    return;
  }
  savingDial.value = true;
  try {
    if (props.editingWorker) {
      const payload: Record<string, unknown> = {
        name: dialForm.name.trim(),
        region: dialForm.region.trim(),
        group: dialForm.group.trim(),
        tags: parseTagsInput(dialForm.tagsText),
        publicHost: dialForm.publicHost.trim(),
        dialEndpoint: dialForm.dialEndpoint.trim(),
        dialProxy: dialForm.dialProxy.trim(),
        dialInsecureTls: dialForm.dialInsecureTls,
      };
      if (dialForm.token.trim()) {
        payload.token = dialForm.token.trim();
      }
      const res = await updateAgentWorker<{ success: boolean; worker?: WorkerInfo; error?: string }>(
        props.editingWorker.id,
        payload,
      );
      if (!res.success) {
        emit('flash', res.error || t('agents.modals.onboard.dialSaveFailed'), true);
        return;
      }
      emit('flash', t('agents.modals.onboard.dialUpdated', { name: res.worker?.name || props.editingWorker.name }));
      emit('saved', res.worker?.id || props.editingWorker.id);
      emit('update:show', false);
    } else {
      const res = await createAgentDialWorker<{ success: boolean; worker?: WorkerInfo; error?: string }>({
        id: dialForm.id.trim() || undefined,
        name: dialForm.name.trim(),
        region: dialForm.region.trim(),
        group: dialForm.group.trim() || undefined,
        tags: parseTagsInput(dialForm.tagsText),
        publicHost: dialForm.publicHost.trim(),
        dialEndpoint: dialForm.dialEndpoint.trim(),
        token: dialForm.token.trim() || undefined,
        dialProxy: dialForm.dialProxy.trim() || undefined,
        dialInsecureTls: dialForm.dialInsecureTls,
      });
      if (!res.success) {
        emit('flash', res.error || t('agents.modals.onboard.dialSaveFailed'), true);
        return;
      }
      emit(
        'flash',
        t('agents.modals.onboard.dialSaved', {
          name: res.worker?.name || dialForm.name.trim() || dialForm.dialEndpoint.trim(),
        }),
      );
      emit('saved', res.worker?.id);
      emit('update:show', false);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    savingDial.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="lg">
      <DialogHeader>
        <DialogTitle class="flex items-center gap-1.5">
          <span>
            {{
              isEditingDial
                ? t('agents.modals.onboard.editDialTitle', { name: editingWorker?.name || '' })
                : isEditingPull
                  ? t('agents.modals.onboard.editPullTitle', { name: editingWorker?.name || '' })
                  : t('agents.modals.onboard.title')
            }}
          </span>
          <SettingHelpTip test-id="onboard-subtitle-tip">
            {{ t('agents.modals.onboard.subtitlePrefix') }}
            <code class="px-1 py-0.5 rounded bg-hover font-mono text-fg">deploy/README.md</code>
            {{ t('agents.modals.onboard.subtitleSuffix') }}
          </SettingHelpTip>
        </DialogTitle>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <!-- Mode Switcher (hidden/locked in edit mode) -->
          <Tabs
            v-if="!isEditingWorker"
            :model-value="onboardMode"
            class="w-full"
            @update:model-value="
              (val) => {
                onboardMode = val as 'pull' | 'dial';
              }
            "
          >
            <TabsList class="flex w-full" variant="modal">
              <TabsTrigger class="px-3" value="pull" variant="modal"
                >{{ t('agents.modals.onboard.modePull') }}
              </TabsTrigger>
              <TabsTrigger class="px-3" value="dial" variant="modal"
                >{{ t('agents.modals.onboard.modeDial') }}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          <!-- PULL MODE -->
          <template v-if="onboardMode === 'pull'">
            <div v-if="!isEditingPull" class="space-y-1">
              <div class="flex items-center justify-between gap-2">
                <div class="flex items-center gap-1 min-w-0">
                  <span class="text-fg-muted">{{ t('agents.modals.onboard.masterEndpointLabel') }}</span>
                  <SettingHelpTip :content="t('agents.modals.onboard.pullTransportNote')" test-id="onboard-pull-tip" />
                </div>
                <div class="flex items-center gap-1 shrink-0">
                  <span
                    :class="
                      (tempToken || '').trim()
                        ? 'bg-status-success-bg text-status-success border-status-success-border'
                        : hasToken
                          ? 'bg-hover text-fg-muted border-line'
                          : 'bg-status-warning-bg text-status-warning border-status-warning-border'
                    "
                    class="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border text-[11px] leading-none shrink-0"
                  >
                    <span
                      :class="(tempToken || '').trim() ? 'bg-emerald-500' : hasToken ? 'bg-fg-subtle' : 'bg-amber-500'"
                      class="h-1.5 w-1.5 rounded-full shrink-0"
                    />
                    {{
                      (tempToken || '').trim()
                        ? t('agents.modals.onboard.tokenAutoFilled')
                        : hasToken
                          ? t('agents.modals.onboard.tokenConfiguredManual')
                          : t('agents.modals.onboard.tokenUnconfigured')
                    }}
                  </span>
                  <SettingHelpTip
                    v-if="!(tempToken || '').trim()"
                    align="end"
                    test-id="onboard-token-tip"
                    tone="warning"
                  >
                    {{ t('agents.modals.onboard.tokenReplaceHintPrefix') }}
                    <code class="px-1 py-0.5 rounded bg-hover font-mono text-fg">&lt;YOUR_WORKER_TOKEN&gt;</code>
                    {{ t('agents.modals.onboard.tokenReplaceHintSuffix') }}
                  </SettingHelpTip>
                </div>
              </div>
              <div
                :title="endpoint || ''"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset/60 flex items-center font-mono text-xs text-fg-muted select-all overflow-hidden"
              >
                <span class="truncate">{{ endpoint || t('agents.modals.onboard.notConfigured') }}</span>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.workerName') }}</span>
                <input
                  v-model="onboardForm.name"
                  :placeholder="t('agents.modals.onboard.namePlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.regionTag') }}</span>
                <input
                  v-model="onboardForm.region"
                  :placeholder="t('agents.modals.onboard.regionPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.workerId') }}</span>
                <input
                  v-model="onboardForm.id"
                  :disabled="isEditingPull"
                  :placeholder="t('agents.modals.onboard.idPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none disabled:opacity-60"
                  type="text"
                />
              </label>
              <label class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.publicHost') }}</span>
                <input
                  v-model="onboardForm.publicHost"
                  :placeholder="t('agents.modals.onboard.publicHostPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label v-if="isEditingPull" class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.hostGroup') }}</span>
                <input
                  v-model="onboardForm.group"
                  :placeholder="t('agents.modals.onboard.hostGroupPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  data-testid="onboard-pull-group-input"
                  list="onboard-host-groups-list"
                  type="text"
                />
                <datalist v-if="(groups || []).length > 0" id="onboard-host-groups-list">
                  <option v-for="grp in groups" :key="grp" :value="grp" />
                </datalist>
              </label>
              <label v-if="isEditingPull" class="space-y-1">
                <span class="block text-fg-muted">主机标签 (Tags)</span>
                <input
                  v-model="onboardForm.tagsText"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  data-testid="onboard-pull-tags-input"
                  placeholder="逗号分隔，如: cn2, streaming, residential"
                  type="text"
                />
              </label>
              <label v-if="!isEditingPull" class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.githubProxyLabel') }}</span>
                <input
                  v-model="onboardForm.githubProxy"
                  :placeholder="t('agents.modals.onboard.githubProxyPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  data-testid="onboard-github-proxy-input"
                  type="text"
                />
              </label>
              <label v-if="!isEditingPull" class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.pullProxyLabel') }}</span>
                <input
                  v-model="onboardForm.proxyUrl"
                  :placeholder="t('agents.modals.onboard.pullProxyPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  data-testid="onboard-pull-proxy-input"
                  type="text"
                />
              </label>
            </div>

            <template v-if="!isEditingPull">
              <div class="flex flex-wrap items-center gap-4">
                <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                  <Switch v-model="onboardForm.withSingbox" />
                  <span class="text-xs sm:text-sm font-medium text-fg-muted">{{
                    t('agents.modals.onboard.enableDualCore')
                  }}</span>
                </label>
                <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                  <Switch v-model="onboardForm.tlsInsecure" data-testid="onboard-tls-insecure-switch" />
                  <span class="text-xs sm:text-sm font-medium text-fg-muted">{{
                    t('agents.modals.onboard.tlsInsecureLabel')
                  }}</span>
                </label>
              </div>

              <!-- Real-time WebSocket Wait-for-Online Status Bar -->
              <div
                :class="
                  newlyOnlineWorker
                    ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                    : 'border-line bg-inset/60 text-fg-muted'
                "
                class="flex flex-wrap items-center justify-between gap-2 rounded-md border px-3 py-2 text-xs"
                data-testid="onboard-wait-online-bar"
              >
                <div class="flex items-center gap-2 min-w-0">
                  <CheckCircle2 v-if="newlyOnlineWorker" class="h-4 w-4 text-emerald-500 shrink-0" />
                  <Radio
                    v-else
                    :class="streamStatus === 'connected' ? 'text-emerald-500 animate-pulse' : 'text-amber-500'"
                    class="h-3.5 w-3.5 shrink-0"
                  />
                  <span class="truncate">
                    {{
                      newlyOnlineWorker
                        ? t('agents.modals.onboard.hostOnlineDetected', {
                            name: newlyOnlineWorker.name || newlyOnlineWorker.id,
                            host: newlyOnlineWorker.publicHost || newlyOnlineWorker.id,
                          })
                        : streamStatus === 'connecting'
                          ? t('agents.modals.onboard.waitingOnlineConnecting')
                          : streamStatus === 'reconnecting'
                            ? t('agents.modals.onboard.waitingOnlineReconnecting')
                            : streamStatus === 'paused'
                              ? t('agents.modals.onboard.waitingOnlinePaused')
                              : t('agents.modals.onboard.waitingOnlineConnected')
                    }}
                  </span>
                </div>
                <Button
                  v-if="newlyOnlineWorker"
                  data-testid="onboard-view-online-host-btn"
                  size="sm"
                  type="button"
                  variant="secondary"
                  @click="
                    emit('select-worker', newlyOnlineWorker.id);
                    emit('update:show', false);
                  "
                >
                  {{ t('agents.modals.onboard.viewOnlineHost') }}
                </Button>
              </div>

              <p class="rounded-md border border-line/70 bg-inset/40 px-3 py-2 text-[11px] text-fg-muted leading-relaxed">
                {{ t('agents.modals.onboard.nextStepsHint') }}
              </p>

              <div class="space-y-2 pt-1 border-t border-line/70">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-fg">{{ t('agents.modals.onboard.pullSnippetTitle') }}</span>
                <button
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                  type="button"
                  @click="copyCurrentSnippet"
                >
                  <Copy class="h-3 w-3" />
                  {{ t('agents.modals.onboard.copy') }}
                </button>
              </div>
              <Tabs
                :model-value="activeOutputTab"
                class="w-full"
                @update:model-value="
                  (val) => {
                    activeOutputTab = val as 'install' | 'args' | 'env';
                  }
                "
              >
                <TabsList class="flex w-full" variant="modal">
                  <TabsTrigger class="px-2.5" value="install" variant="modal"
                    >{{ t('agents.modals.onboard.tabInstall') }}
                  </TabsTrigger>
                  <TabsTrigger class="px-2.5" value="args" variant="modal"
                    >{{ t('agents.modals.onboard.tabArgs') }}
                  </TabsTrigger>
                  <TabsTrigger class="px-2.5" value="env" variant="modal">worker.env</TabsTrigger>
                </TabsList>
              </Tabs>
              <pre
                class="overflow-x-auto rounded-md modal-inset-surface text-fg p-3.5 font-mono text-xs leading-relaxed whitespace-pre"
                >{{ activePullSnippet }}</pre>
              </div>
            </template>
          </template>

          <!-- DIAL MODE -->
          <template v-else>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.workerName') }}</span>
                <input
                  v-model="dialForm.name"
                  :placeholder="t('agents.modals.onboard.namePlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.regionTag') }}</span>
                <input
                  v-model="dialForm.region"
                  :placeholder="t('agents.modals.onboard.regionPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.publicHost') }}</span>
                <input
                  v-model="dialForm.publicHost"
                  :placeholder="t('agents.modals.onboard.publicHostPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label v-if="!isEditingDial" class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.workerId') }}</span>
                <input
                  v-model="dialForm.id"
                  :placeholder="t('agents.modals.onboard.idPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="space-y-1 sm:col-span-2">
                <span class="block text-fg-muted">主机标签 (Tags)</span>
                <input
                  v-model="dialForm.tagsText"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                  data-testid="onboard-dial-tags-input"
                  placeholder="逗号分隔，如: cn2, streaming, residential"
                  type="text"
                />
              </label>
              <label class="space-y-1 sm:col-span-2">
                <div class="flex items-center justify-between gap-2">
                  <div class="flex items-center gap-1 min-w-0">
                    <span class="block text-fg-muted">{{ t('agents.modals.onboard.dialEndpoint') }}</span>
                    <SettingHelpTip :content="t('agents.modals.onboard.dialIntro')" test-id="onboard-dial-tip" />
                  </div>
                  <button
                    class="inline-flex items-center gap-1 text-[11px] text-fg-muted hover:text-fg transition-colors"
                    type="button"
                    @click="generateRandomSecretPath"
                  >
                    <RefreshCw class="h-3 w-3" />
                    {{ t('agents.modals.onboard.generatePath') }}
                  </button>
                </div>
                <input
                  v-model="dialForm.dialEndpoint"
                  :placeholder="t('agents.modals.onboard.dialEndpointPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="space-y-1">
                <div class="flex items-center justify-between gap-2">
                  <span class="block text-fg-muted">{{ t('agents.modals.onboard.dialToken') }}</span>
                  <button
                    class="inline-flex items-center gap-1 text-[11px] text-fg-muted hover:text-fg transition-colors"
                    type="button"
                    @click="generateRandomDialToken"
                  >
                    <RefreshCw class="h-3 w-3" />
                    {{ t('agents.modals.onboard.generateToken') }}
                  </button>
                </div>
                <input
                  v-model="dialForm.token"
                  :placeholder="
                    isEditingDial
                      ? t('agents.modals.onboard.dialTokenEditPlaceholder')
                      : t('agents.modals.onboard.dialTokenPlaceholder')
                  "
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
              <label class="space-y-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.dialProxy') }}</span>
                <input
                  v-model="dialForm.dialProxy"
                  :placeholder="t('agents.modals.onboard.dialProxyPlaceholder')"
                  class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  type="text"
                />
              </label>
            </div>

            <div class="space-y-1.5">
              <div class="flex items-center gap-1">
                <span class="block text-fg-muted">{{ t('agents.modals.onboard.dialTlsModeLabel') }}</span>
                <SettingHelpTip :content="dialTlsHint" test-id="onboard-dial-tls-tip" />
              </div>
              <Tabs
                :model-value="dialTlsMode"
                class="w-full"
                @update:model-value="(val) => selectDialTlsMode(val as 'self-signed' | 'acme' | 'proxy')"
              >
                <TabsList class="flex w-full" variant="modal">
                  <TabsTrigger value="self-signed" variant="modal"
                    >{{ t('agents.modals.onboard.dialTlsSelfSigned') }}
                  </TabsTrigger>
                  <TabsTrigger value="acme" variant="modal">{{ t('agents.modals.onboard.dialTlsAcme') }}</TabsTrigger>
                  <TabsTrigger value="proxy" variant="modal">{{ t('agents.modals.onboard.dialTlsProxy') }}</TabsTrigger>
                </TabsList>
              </Tabs>
            </div>

            <div class="flex flex-wrap items-center gap-4">
              <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                <Switch v-model="dialForm.dialInsecureTls" />
                <span class="text-xs font-medium text-fg-muted">{{ t('agents.modals.onboard.dialInsecureTls') }}</span>
              </label>
              <label v-if="!isEditingDial" class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                <Switch v-model="dialForm.withSingbox" />
                <span class="text-xs font-medium text-fg-muted">{{ t('agents.modals.onboard.enableDualCore') }}</span>
              </label>
            </div>

            <div class="space-y-2 pt-1 border-t border-line/70">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-fg">{{ t('agents.modals.onboard.dialListenSnippetTitle') }}</span>
                <button
                  class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                  type="button"
                  @click="copyCurrentSnippet"
                >
                  <Copy class="h-3 w-3" />
                  {{ t('agents.modals.onboard.copy') }}
                </button>
              </div>
              <Tabs
                :model-value="activeOutputTab"
                class="w-full"
                @update:model-value="
                  (val) => {
                    activeOutputTab = val as 'install' | 'args' | 'env';
                  }
                "
              >
                <TabsList class="flex w-full" variant="modal">
                  <TabsTrigger class="px-2.5" value="install" variant="modal"
                    >{{ t('agents.modals.onboard.tabInstall') }}
                  </TabsTrigger>
                  <TabsTrigger class="px-2.5" value="args" variant="modal"
                    >{{ t('agents.modals.onboard.tabArgs') }}
                  </TabsTrigger>
                  <TabsTrigger class="px-2.5" value="env" variant="modal">worker.env</TabsTrigger>
                </TabsList>
              </Tabs>
              <p
                v-if="editingCustomDialToken"
                class="rounded-md border border-amber-500/30 bg-amber-500/10 px-2.5 py-1.5 text-[11px] leading-relaxed text-amber-700 dark:text-amber-300"
              >
                {{ t('agents.modals.onboard.dialCustomTokenHint') }}
              </p>
              <pre
                class="overflow-x-auto rounded-md modal-inset-surface text-fg p-3.5 font-mono text-xs leading-relaxed whitespace-pre"
                >{{ activeDialSnippet }}</pre>
            </div>
          </template>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.onboard.close') }}
        </Button>
        <Button
          v-if="isEditingPull"
          :disabled="savingPull"
          data-testid="onboard-save-pull-btn"
          type="button"
          @click="savePullWorker"
        >
          <Loader2 v-if="savingPull" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ t('agents.modals.onboard.saveChanges') }}</span>
        </Button>
        <Button v-else-if="onboardMode === 'dial'" :disabled="savingDial" type="button" @click="saveDialWorker">
          <Loader2 v-if="savingDial" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{
            isEditingDial ? t('agents.modals.onboard.saveChanges') : t('agents.modals.onboard.saveAndConnect')
          }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
