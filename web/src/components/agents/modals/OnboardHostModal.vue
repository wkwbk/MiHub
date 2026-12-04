<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { Copy } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { Switch } from '@/components/ui/switch/index.js';
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';

const props = defineProps<{
  show: boolean;
  endpoint: string;
  hasToken: boolean;
  tempToken?: string;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const INSTALL_WORKER_SCRIPT_URL =
  'https://raw.githubusercontent.com/wkwbk/MiHub/main/deploy/scripts/mihub-worker.sh';

const activeOutputTab = ref<'install' | 'args' | 'env'>('install');

const onboardForm = reactive({
  name: '',
  region: 'JP',
  id: '',
  publicHost: '',
  withSingbox: false,
});

function escapeDoubleQuoted(value: string): string {
  return value.replaceAll('\\', '\\\\').replaceAll('"', '\\"').replaceAll('$', '\\$').replaceAll('`', '\\`');
}

const onboardArgsSnippet = computed(() => {
  const master = escapeDoubleQuoted(props.endpoint.trim() || 'https://master.example.com');
  const token = escapeDoubleQuoted((props.tempToken || '').trim() || '<YOUR_WORKER_TOKEN>');
  const parts = [`--master "${master}"`, `--token "${token}"`];
  if (onboardForm.name.trim()) parts.push(`--name "${escapeDoubleQuoted(onboardForm.name.trim())}"`);
  if (onboardForm.region.trim()) parts.push(`--region "${escapeDoubleQuoted(onboardForm.region.trim())}"`);
  if (onboardForm.id.trim()) parts.push(`--id "${escapeDoubleQuoted(onboardForm.id.trim())}"`);
  if (onboardForm.publicHost.trim()) parts.push(`--public-host "${escapeDoubleQuoted(onboardForm.publicHost.trim())}"`);
  if (onboardForm.withSingbox) parts.push('--with-singbox');
  return parts.join(' ');
});

const onboardInstallSnippet = computed(
  () => `curl -fsSL ${INSTALL_WORKER_SCRIPT_URL} | sudo bash -s -- ${onboardArgsSnippet.value}`,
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
  return lines.join('\n');
});

async function copyOnboardSnippet(kind: 'install' | 'args' | 'env') {
  const text =
    kind === 'install'
      ? onboardInstallSnippet.value
      : kind === 'args'
        ? onboardArgsSnippet.value
        : onboardEnvSnippet.value;
  const ok = await copyTextToClipboard(text);
  emit('flash', ok ? t('agents.modals.onboard.copied') : t('agents.modals.onboard.copyFailed'), !ok);
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="lg">
      <DialogHeader>
        <DialogTitle>{{ t('agents.modals.onboard.title') }}</DialogTitle>
        <p class="text-xs text-fg-muted mt-0.5">
          {{ t('agents.modals.onboard.subtitlePrefix') }} <code class="px-1 py-0.5 rounded bg-hover font-mono text-fg">deploy/README.md</code> {{ t('agents.modals.onboard.subtitleSuffix') }}
        </p>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
        <div class="modal-section-card rounded-md px-3.5 py-2.5 flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2 min-w-0">
            <span class="text-fg-muted shrink-0">Master</span>
            <span class="font-mono text-fg truncate" :title="endpoint || ''">{{ endpoint || t('agents.modals.onboard.notConfigured') }}</span>
          </div>
          <span
            class="px-2 py-0.5 rounded-md border text-[11px] shrink-0"
            :class="
              (tempToken || '').trim()
                ? 'bg-status-success-bg text-status-success border-status-success-border'
                : hasToken
                  ? 'bg-hover text-fg-muted border-line'
                  : 'bg-status-warning-bg text-status-warning border-status-warning-border'
            "
          >
            {{
              (tempToken || '').trim()
                ? t('agents.modals.onboard.tokenAutoFilled')
                : hasToken
                  ? t('agents.modals.onboard.tokenConfiguredManual')
                  : t('agents.modals.onboard.tokenUnconfigured')
            }}
          </span>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <label class="space-y-1">
            <span class="block text-fg-muted">{{ t('agents.modals.onboard.workerName') }}</span>
            <input
              v-model="onboardForm.name"
              type="text"
              :placeholder="t('agents.modals.onboard.namePlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="space-y-1">
            <span class="block text-fg-muted">{{ t('agents.modals.onboard.regionTag') }}</span>
            <input
              v-model="onboardForm.region"
              type="text"
              :placeholder="t('agents.modals.onboard.regionPlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="space-y-1">
            <span class="block text-fg-muted">{{ t('agents.modals.onboard.workerId') }}</span>
            <input
              v-model="onboardForm.id"
              type="text"
              :placeholder="t('agents.modals.onboard.idPlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
            />
          </label>
          <label class="space-y-1">
            <span class="block text-fg-muted">{{ t('agents.modals.onboard.publicHost') }}</span>
            <input
              v-model="onboardForm.publicHost"
              type="text"
              :placeholder="t('agents.modals.onboard.publicHostPlaceholder')"
              class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
            />
          </label>
        </div>

        <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
          <Switch v-model="onboardForm.withSingbox" />
          <span class="text-xs sm:text-sm font-medium text-fg-muted">{{ t('agents.modals.onboard.enableDualCore') }}</span>
        </label>

        <div class="space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <Tabs :model-value="activeOutputTab" @update:model-value="(val) => { activeOutputTab = val as 'install' | 'args' | 'env'; }">
              <TabsList variant="modal">
                <TabsTrigger class="px-2.5" value="install" variant="modal">{{ t('agents.modals.onboard.tabInstall') }}</TabsTrigger>
                <TabsTrigger class="px-2.5" value="args" variant="modal">{{ t('agents.modals.onboard.tabArgs') }}</TabsTrigger>
                <TabsTrigger class="px-2.5" value="env" variant="modal">worker.env</TabsTrigger>
              </TabsList>
            </Tabs>
            <button
              type="button"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors"
              @click="copyOnboardSnippet(activeOutputTab)"
            >
              <Copy class="h-3 w-3" />
              {{ t('agents.modals.onboard.copy') }}
            </button>
          </div>
          <pre class="overflow-x-auto rounded-md modal-inset-surface text-fg p-3.5 font-mono text-xs leading-relaxed whitespace-pre">{{
            activeOutputTab === 'install'
              ? onboardInstallSnippet
              : activeOutputTab === 'args'
                ? onboardArgsSnippet
                : onboardEnvSnippet
          }}</pre>
          <p v-if="!(tempToken || '').trim()" class="text-[11px] text-fg-muted">
            {{ t('agents.modals.onboard.tokenReplaceHintPrefix') }} <code class="px-1 py-0.5 rounded bg-hover font-mono text-fg">&lt;YOUR_WORKER_TOKEN&gt;</code> {{ t('agents.modals.onboard.tokenReplaceHintSuffix') }}
          </p>
        </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">{{ t('agents.modals.onboard.close') }}</Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
