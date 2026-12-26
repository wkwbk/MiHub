<script lang="ts" setup>
import { computed, onUnmounted, ref, watch } from 'vue';
import { Check, Copy, Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { deleteAgentWorker } from '@/lib/agent-api.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { BLURRED_IP_CLASS, getPublicHostText } from '@/components/agents/constants.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import type { WorkerInfo } from '@/components/agents/types.js';

const props = defineProps<{
  show: boolean;
  worker: WorkerInfo | null;
  hidePublicIp: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  flash: [msg: string, isError?: boolean];
  deleted: [workerId: string];
}>();

const { t } = useI18n();

const deleteRevokeReconnect = ref(false);
const deleteUninstallPurge = ref(false);
const uninstallCmdCopied = ref(false);
const deletingWorker = ref(false);
let uninstallCopyTimer: ReturnType<typeof setTimeout> | null = null;

const deleteUninstallCommand = computed(() =>
  deleteUninstallPurge.value
    ? 'sudo /usr/local/bin/mihub-worker uninstall --purge'
    : 'sudo /usr/local/bin/mihub-worker uninstall',
);

function clearCopyTimer() {
  if (uninstallCopyTimer) {
    clearTimeout(uninstallCopyTimer);
    uninstallCopyTimer = null;
  }
}

watch(
  () => [props.show, props.worker] as const,
  ([open, wk]) => {
    if (open && wk) {
      deleteRevokeReconnect.value = Boolean(wk.online && wk.connectionMode !== 'dial');
      deleteUninstallPurge.value = false;
      uninstallCmdCopied.value = false;
      clearCopyTimer();
    }
  },
  { immediate: true },
);

onUnmounted(() => {
  clearCopyTimer();
});

async function copyDeleteUninstallCommand() {
  const ok = await copyTextToClipboard(deleteUninstallCommand.value);
  if (ok) {
    uninstallCmdCopied.value = true;
    clearCopyTimer();
    uninstallCopyTimer = setTimeout(() => {
      uninstallCmdCopied.value = false;
      uninstallCopyTimer = null;
    }, 1800);
    emit('flash', t('agents.hub.removeWorkerUninstallCopied'));
  } else {
    emit('flash', t('agents.hub.removeWorkerUninstallCopyFailed'), true);
  }
}

async function confirmDeleteWorker() {
  const target = props.worker;
  if (!target) return;
  deletingWorker.value = true;
  try {
    const revoke = target.connectionMode !== 'dial' && deleteRevokeReconnect.value;
    const res = await deleteAgentWorker<{
      success: boolean;
      revoked?: boolean;
      deletedInboundsCount?: number;
      error?: string;
    }>(target.id, { revoke });
    if (!res.success) {
      emit('flash', res.error || t('agents.hub.removeWorkerFailed'), true);
      return;
    }
    emit('update:show', false);
    deleteRevokeReconnect.value = false;
    emit(
      'flash',
      t(res.revoked ? 'agents.hub.removeWorkerSuccessRevoked' : 'agents.hub.removeWorkerSuccess', {
        name: target.name,
        inbounds: res.deletedInboundsCount ?? 0,
      }),
    );
    emit('deleted', target.id);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    deletingWorker.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="sm">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <DialogTitle class="text-base font-semibold text-fg truncate">
            {{ t('agents.hub.removeWorkerTitle') }}
          </DialogTitle>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>
      <DialogBody>
        <div class="space-y-2.5 text-xs">
          <p class="text-fg">
            {{ t('agents.hub.removeWorkerConfirmPrefix') }}
            <strong class="font-semibold">{{ worker?.name }}</strong>
            <span class="font-mono text-fg-muted">
              (<span :class="hidePublicIp && worker?.publicHost?.trim() ? BLURRED_IP_CLASS : ''" class="inline-block">{{
                getPublicHostText(worker?.publicHost)
              }}</span
              >)
            </span>
            {{ t('agents.hub.removeWorkerConfirmSuffix') }}
          </p>
          <div v-if="worker?.online" class="callout-warning">
            {{ t('agents.hub.removeWorkerOnlineWarning') }}
          </div>
          <div
            v-if="worker && worker.connectionMode !== 'dial'"
            class="rounded-md border border-line bg-inset p-2.5 space-y-2"
          >
            <div class="flex items-center justify-between gap-3">
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg">{{ t('agents.hub.removeWorkerRevokeLabel') }}</span>
                <SettingHelpTip :content="t('agents.hub.removeWorkerRevokeHint')" />
              </div>
              <Switch v-model="deleteRevokeReconnect" class="shrink-0" />
            </div>
            <div class="border-t border-line-subtle pt-2 space-y-1.5">
              <div class="flex items-center justify-between gap-2">
                <span class="text-xs font-medium text-fg">{{ t('agents.hub.removeWorkerUninstallTitle') }}</span>
                <button
                  class="inline-flex h-6 px-2 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line bg-surface text-[11px] font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors shrink-0"
                  data-testid="copy-uninstall-cmd-btn"
                  type="button"
                  @click="copyDeleteUninstallCommand"
                >
                  <Check v-if="uninstallCmdCopied" class="h-3 w-3 text-tone-success" />
                  <Copy v-else class="h-3 w-3" />
                  <span>{{ uninstallCmdCopied ? t('agents.hub.copied') : t('agents.hub.copy') }}</span>
                </button>
              </div>
              <div class="rounded-md border border-line bg-surface overflow-hidden">
                <ScrollArea horizontal>
                  <pre
                    class="px-2.5 py-2 font-mono text-[11px] text-fg select-all whitespace-pre"
                    data-testid="remove-worker-uninstall-cmd"
                    >{{ deleteUninstallCommand }}</pre>
                </ScrollArea>
              </div>
              <label class="flex items-center justify-between gap-3 cursor-pointer pt-0.5">
                <span class="text-[11px] text-fg-muted">{{ t('agents.hub.removeWorkerUninstallPurgeLabel') }}</span>
                <Switch v-model="deleteUninstallPurge" />
              </label>
            </div>
          </div>
          <div class="callout-danger">
            {{ t('agents.hub.removeWorkerDangerBefore', { count: worker?.inboundsCount ?? 0 })
            }}{{ t('agents.hub.removeWorkerDangerAfter') }}
          </div>
        </div>
      </DialogBody>
      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)"
          >{{ t('agents.hub.cancel') }}
        </Button>
        <Button :disabled="deletingWorker" type="button" variant="destructive" @click="confirmDeleteWorker">
          <Loader2 v-if="deletingWorker" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{ t('agents.hub.confirmRemove') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
