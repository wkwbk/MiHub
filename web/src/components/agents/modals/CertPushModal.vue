<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Loader2, Send, Wifi, WifiOff } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { pushAgentCert } from '@/lib/agent-api.js';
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
import { Checkbox } from '@/components/ui/checkbox/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import type { ManagedCertInfo, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  cert: ManagedCertInfo | null;
  workers: WorkerInfo[];
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  pushed: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const selectedWorkerIds = ref<string[]>([]);
const pushing = ref(false);

const onlineWorkers = computed(() => props.workers.filter((w) => w.online));

watch(
  () => [props.show, props.cert] as const,
  ([open, cert]) => {
    if (!open || !cert) return;
    if (cert.targetWorkerIds && cert.targetWorkerIds.length > 0) {
      selectedWorkerIds.value = [...cert.targetWorkerIds];
    } else {
      selectedWorkerIds.value = onlineWorkers.value.map((w) => w.id);
    }
  },
  { immediate: true },
);

function toggleWorkerSelection(workerId: string) {
  if (selectedWorkerIds.value.includes(workerId)) {
    selectedWorkerIds.value = selectedWorkerIds.value.filter((id) => id !== workerId);
  } else {
    selectedWorkerIds.value = [...selectedWorkerIds.value, workerId];
  }
}

async function handlePush(pushAll: boolean) {
  if (!props.cert) return;
  if (!pushAll && selectedWorkerIds.value.length === 0) {
    emit('flash', t('agents.modals.cloudflare.pushWorkerRequired'), true);
    return;
  }
  pushing.value = true;
  try {
    const res = await pushAgentCert<{ success: boolean; queuedCount?: number; error?: string }>(
      props.cert.domain,
      pushAll ? { all: true } : { workerIds: selectedWorkerIds.value },
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.certPushFailed'), true);
      return;
    }
    emit(
      'flash',
      t('agents.modals.cloudflare.certPushSuccess', { count: res.queuedCount ?? 0, domain: props.cert.domain }),
    );
    emit('pushed');
    emit('update:show', false);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    pushing.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2 min-w-0">
            <Send class="h-4 w-4 text-fg shrink-0" />
            <DialogTitle class="truncate">
              {{ t('agents.modals.cloudflare.pushModalTitle', { domain: cert?.domain || '' }) }}
            </DialogTitle>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody>
        <div class="space-y-3 text-xs">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-fg-muted">{{ t('agents.modals.cloudflare.pushTargetsHint') }}</span>
            <button
              :disabled="pushing || workers.length === 0"
              class="inline-flex h-7 px-2.5 items-center justify-center gap-1 whitespace-nowrap rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors disabled:opacity-50 cursor-pointer"
              type="button"
              @click="handlePush(true)"
            >
              {{ t('agents.modals.cloudflare.pushAllOnline', { count: workers.length }) }}
            </button>
          </div>

          <div class="flex flex-wrap gap-2">
            <label
              v-for="wk in workers"
              :key="wk.id"
              class="inline-flex h-7 items-center gap-1.5 px-2.5 rounded-md border border-line bg-surface cursor-pointer select-none"
            >
              <Checkbox
                :model-value="selectedWorkerIds.includes(wk.id)"
                @update:model-value="toggleWorkerSelection(wk.id)"
              />
              <Wifi
                v-if="wk.online"
                :title="t('agents.telemetry.online')"
                aria-hidden="true"
                class="h-3.5 w-3.5 text-emerald-500 shrink-0"
              />
              <WifiOff
                v-else
                :title="t('agents.telemetry.offline')"
                aria-hidden="true"
                class="h-3.5 w-3.5 text-fg-muted shrink-0"
              />
              <CountryFlag :code="wk.region" size="xs" />
              <span :class="wk.online ? 'text-fg' : 'text-fg-muted'">{{ wk.name }}</span>
            </label>
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.cloudflare.cancel') }}
        </Button>
        <Button
          :disabled="pushing || selectedWorkerIds.length === 0"
          data-testid="cert-push-submit"
          type="button"
          @click="handlePush(false)"
        >
          <Loader2 v-if="pushing" class="h-3.5 w-3.5 animate-spin mr-1.5" />
          {{
            pushing
              ? t('agents.modals.cloudflare.pushing')
              : t('agents.modals.cloudflare.pushSelected', { count: selectedWorkerIds.length })
          }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
