<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { BarChart3, Loader2 } from '@lucide/vue';
import type { AgentUserTrafficHistoryPoint, UserSpec } from '@/core/agent-types.js';
import { fetchAgentUserTrafficHistory } from '@/lib/agent-api.js';
import { formatBytes } from '@/core/utils/format-utils.js';
import { useI18n } from '@/i18n/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import TrafficPair from '@/components/shared/TrafficPair.vue';

const props = withDefaults(
  defineProps<{
    show: boolean;
    user?: UserSpec | null;
  }>(),
  {
    user: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
}>();

const { t } = useI18n();
const hours = ref<number>(24);
const loading = ref(false);
const items = ref<AgentUserTrafficHistoryPoint[]>([]);

const totalUp = computed(() => items.value.reduce((acc, p) => acc + (p.up || 0), 0));
const totalDown = computed(() => items.value.reduce((acc, p) => acc + (p.down || 0), 0));

async function loadHistory() {
  if (!props.show || !props.user?.id) return;
  loading.value = true;
  try {
    const res = await fetchAgentUserTrafficHistory(props.user.id, hours.value);
    items.value = res.success && Array.isArray(res.items) ? res.items : [];
  } catch {
    items.value = [];
  } finally {
    loading.value = false;
  }
}

watch(
  () => [props.show, props.user?.id, hours.value] as const,
  ([open]) => {
    if (open) {
      void loadHistory();
    } else {
      items.value = [];
    }
  },
  { immediate: true },
);
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" size="2xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <BarChart3 class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate"> {{ t('members.historyDialogTitle') }} · {{ user?.email }} </DialogTitle>
            </div>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody>
        <div class="space-y-3 text-xs">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-1.5">
              <Button
                v-for="opt in [
                  { h: 24, label: t('members.historyWindow24h') },
                  { h: 168, label: t('members.historyWindow7d') },
                  { h: 720, label: t('members.historyWindow30d') },
                ]"
                :key="opt.h"
                :variant="hours === opt.h ? 'default' : 'secondary'"
                size="xs"
                type="button"
                @click="hours = opt.h"
              >
                {{ opt.label }}
              </Button>
            </div>
            <TrafficPair :down="formatBytes(totalDown)" :up="formatBytes(totalUp)" />
          </div>

          <div v-if="loading" class="py-8 flex items-center justify-center gap-2 text-fg-muted">
            <Loader2 class="h-4 w-4 animate-spin" />
            <span>{{ t('members.historyLoading') }}</span>
          </div>

          <div v-else-if="items.length === 0" class="py-8 text-center text-fg-subtle">
            {{ t('agents.users.trafficHistoryEmpty') }}
          </div>

          <div v-else class="max-h-72 overflow-y-auto rounded-md border border-line divide-y divide-line-subtle">
            <div
              v-for="pt in items"
              :key="pt.hour"
              class="px-3 py-2 flex items-center justify-between gap-3 font-mono text-[11px]"
            >
              <span class="text-fg-muted">{{ pt.hour }}</span>
              <TrafficPair :down="formatBytes(pt.down)" :up="formatBytes(pt.up)" density="compact" />
            </div>
          </div>
        </div>
      </DialogBody>
    </DialogContent>
  </Dialog>
</template>
