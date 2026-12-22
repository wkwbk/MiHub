<script lang="ts" setup>
import { computed } from 'vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { useI18n } from '@/i18n/index.js';
import type { OperatorDedupParams } from '@/core/types.js';

const props = withDefaults(
  defineProps<{
    modelValue?: OperatorDedupParams;
  }>(),
  {
    modelValue: () => ({}),
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: OperatorDedupParams];
}>();
const { t } = useI18n();

const protocolOptions = ['vless', 'vmess', 'trojan', 'ss', 'hysteria2', 'tuic', 'socks5'];

const params = computed<OperatorDedupParams>({
  get: () => ({
    mode: 'serverPort' as const,
    includeProtocol: true,
    ...props.modelValue,
    prefer: {
      protocolOrder: [],
      ...props.modelValue?.prefer,
    },
  }),
  set: (val: OperatorDedupParams) => emit('update:modelValue', val),
});

const updateValue = (patch: Partial<OperatorDedupParams>): void => {
  params.value = {
    ...params.value,
    ...patch,
  };
};

const toggleProtocol = (protocol: string): void => {
  const current = new Set(params.value.prefer?.protocolOrder || []);
  if (current.has(protocol)) {
    current.delete(protocol);
  } else {
    current.add(protocol);
  }

  updateValue({
    prefer: {
      ...params.value.prefer,
      protocolOrder: Array.from(current),
    },
  });
};
</script>

<template>
  <div class="space-y-4">
    <div class="grid gap-4 md:grid-cols-2">
      <div class="space-y-2">
        <label class="block text-xs font-semibold uppercase tracking-tight text-fg-muted">{{
          t('operators.dedupMode')
        }}</label>
        <Select
          :model-value="params.mode"
          @update:model-value="updateValue({ mode: String($event ?? 'serverPort') as 'serverPort' | 'url' })"
        >
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="serverPort">{{ t('operators.dedupServerPort') }}</SelectItem>
            <SelectItem value="url">{{ t('operators.dedupFullUrl') }}</SelectItem>
          </SelectContent>
        </Select>
        <p class="text-xs text-fg-subtle">
          {{ t('operators.dedupModeHint') }}
        </p>
      </div>

      <div class="space-y-2">
        <label class="block text-xs font-semibold uppercase tracking-tight text-fg-muted">{{
          t('operators.includeProtocolDedup')
        }}</label>
        <div class="grid h-9 grid-cols-2 gap-1 rounded-md border border-line bg-inset p-1">
          <button
            :class="
              params.includeProtocol
                ? 'border-line-strong bg-active font-semibold text-fg'
                : 'border-transparent text-fg-muted hover:bg-hover hover:text-fg'
            "
            class="rounded-sm border px-2.5 text-xs font-medium transition-colors whitespace-nowrap"
            type="button"
            @click="updateValue({ includeProtocol: true })"
          >
            {{ t('operators.statusOn') }}
          </button>
          <button
            :class="
              !params.includeProtocol
                ? 'border-line-strong bg-active font-semibold text-fg'
                : 'border-transparent text-fg-muted hover:bg-hover hover:text-fg'
            "
            class="rounded-sm border px-2.5 text-xs font-medium transition-colors whitespace-nowrap"
            type="button"
            @click="updateValue({ includeProtocol: false })"
          >
            {{ t('operators.statusOff') }}
          </button>
        </div>
        <p class="text-xs text-fg-subtle">
          {{ t('operators.includeProtocolDedupHint') }}
        </p>
      </div>
    </div>

    <div class="space-y-2">
      <label class="block text-xs font-semibold uppercase tracking-tight text-fg-muted">{{
        t('operators.preferredProtocols')
      }}</label>
      <div class="flex flex-wrap gap-2 rounded-md border border-line bg-transparent p-3">
        <button
          v-for="protocol in protocolOptions"
          :key="protocol"
          :class="
            (params.prefer?.protocolOrder || []).includes(protocol)
              ? 'border-line-strong bg-active font-semibold text-fg'
              : 'border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg'
          "
          class="rounded-md border px-3 py-1.5 font-mono text-xs font-medium uppercase transition-colors cursor-pointer"
          @click="toggleProtocol(protocol)"
        >
          {{ protocol }}
        </button>
      </div>
      <p class="text-xs text-fg-subtle">
        {{ t('operators.preferredProtocolsHint') }}
      </p>
    </div>
  </div>
</template>
