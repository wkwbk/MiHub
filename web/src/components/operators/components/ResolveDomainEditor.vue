<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import type { OperatorResolveDomainParams } from '@/core/types.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';

const props = withDefaults(
  defineProps<{
    modelValue?: OperatorResolveDomainParams;
  }>(),
  {
    modelValue: () => ({}),
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: OperatorResolveDomainParams];
}>();

const { t } = useI18n();

const params = computed(() => ({
  provider: (props.modelValue.provider || 'auto') as NonNullable<OperatorResolveDomainParams['provider']>,
  ipType: (props.modelValue.ipType || 'IPv4') as NonNullable<OperatorResolveDomainParams['ipType']>,
  removeUnresolved: Boolean(props.modelValue.removeUnresolved),
}));

const patch = (next: Partial<OperatorResolveDomainParams>) => {
  emit('update:modelValue', {
    ...params.value,
    ...next,
  });
};
</script>

<template>
  <div class="space-y-4">
    <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div class="space-y-1.5">
        <Label>{{ t('operators.resolveProvider') }}</Label>
        <Select
          :model-value="params.provider"
          @update:model-value="patch({ provider: String($event || 'auto') as OperatorResolveDomainParams['provider'] })"
        >
          <SelectTrigger size="sm" data-testid="resolve-domain-provider">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="auto">{{ t('operators.resolveProviderAuto') }}</SelectItem>
            <SelectItem value="cloudflare">Cloudflare DoH</SelectItem>
            <SelectItem value="alidns">AliDNS DoH</SelectItem>
            <SelectItem value="dnspod">DNSPod DoH</SelectItem>
            <SelectItem value="google">Google DoH</SelectItem>
            <SelectItem value="system">{{ t('operators.resolveProviderSystem') }}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="space-y-1.5">
        <Label>{{ t('operators.resolveIpType') }}</Label>
        <Select
          :model-value="params.ipType"
          @update:model-value="patch({ ipType: String($event || 'IPv4') as OperatorResolveDomainParams['ipType'] })"
        >
          <SelectTrigger size="sm" data-testid="resolve-domain-ip-type">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="IPv4">IPv4 (A)</SelectItem>
            <SelectItem value="IPv6">IPv6 (AAAA)</SelectItem>
            <SelectItem value="IPv4First">{{ t('operators.resolveIpv4First') }}</SelectItem>
            <SelectItem value="IPv6First">{{ t('operators.resolveIpv6First') }}</SelectItem>
          </SelectContent>
        </Select>
      </div>
    </div>

    <div class="flex items-center justify-between rounded-md border border-line bg-inset/40 px-3 py-2.5">
      <div>
        <div class="text-xs font-medium text-fg">{{ t('operators.resolveRemoveUnresolved') }}</div>
        <div class="text-xs text-fg-muted mt-0.5">{{ t('operators.resolveRemoveUnresolvedHint') }}</div>
      </div>
      <Switch
        :model-value="params.removeUnresolved"
        data-testid="resolve-domain-remove-unresolved"
        @update:model-value="patch({ removeUnresolved: $event })"
      />
    </div>

    <p class="text-xs text-fg-subtle">{{ t('operators.resolvePreserveHint') }}</p>
  </div>
</template>
