<script lang="ts" setup>
import { computed, ref } from 'vue';
import { ChevronRight } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import type { OperatorSetPropertyMatch, OperatorSetPropertyParams } from '@/core/types.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';

const props = withDefaults(
  defineProps<{
    modelValue?: OperatorSetPropertyParams;
  }>(),
  {
    modelValue: () => ({}),
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: OperatorSetPropertyParams];
}>();

const { t, locale } = useI18n();

const showScope = ref(Boolean(props.modelValue?.match?.enabled));

const normalizeTri = (v: unknown): 'keep' | 'true' | 'false' => {
  if (v === true || v === 'true') return 'true';
  if (v === false || v === 'false') return 'false';
  return 'keep';
};

const params = computed(() => {
  const m = props.modelValue.match;
  return {
    udp: normalizeTri(props.modelValue.udp),
    tfo: normalizeTri(props.modelValue.tfo),
    skipCertVerify: normalizeTri(props.modelValue.skipCertVerify),
    dialerProxy: typeof props.modelValue.dialerProxy === 'string' ? props.modelValue.dialerProxy : '',
    clearDialerProxy: Boolean(props.modelValue.clearDialerProxy),
    interfaceName: typeof props.modelValue.interfaceName === 'string' ? props.modelValue.interfaceName : '',
    ipVersion: typeof props.modelValue.ipVersion === 'string' ? props.modelValue.ipVersion : '',
    match: {
      enabled: Boolean(m?.enabled),
      pattern: typeof m?.pattern === 'string' ? m.pattern : '',
      protocols: Array.isArray(m?.protocols) ? m.protocols : [],
      regions: Array.isArray(m?.regions) ? m.regions : [],
    },
  };
});

const patch = (next: Partial<OperatorSetPropertyParams>) => {
  emit('update:modelValue', {
    ...params.value,
    ...next,
  });
};

const patchMatch = (next: Partial<OperatorSetPropertyMatch>) => {
  patch({
    match: {
      ...params.value.match,
      ...next,
    },
  });
};

const commonProtocols = ['vless', 'vmess', 'trojan', 'ss', 'hysteria2', 'socks'];
const commonRegions = ['香港', '美国', '日本', '新加坡', '台湾', '韩国', '英国', '德国'];
const regionLabels: Record<string, string> = {
  香港: 'Hong Kong',
  美国: 'United States',
  日本: 'Japan',
  新加坡: 'Singapore',
  台湾: 'Taiwan',
  韩国: 'South Korea',
  英国: 'United Kingdom',
  德国: 'Germany',
};
const regionLabel = (region: string): string =>
  locale.value === 'en-US' ? regionLabels[region] || region : region;

const toggleMatchList = (key: 'protocols' | 'regions', value: string) => {
  const next = new Set(params.value.match[key]);
  if (next.has(value)) next.delete(value);
  else next.add(value);
  patchMatch({ [key]: Array.from(next) });
};
</script>

<template>
  <div class="space-y-4">
    <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
      <div class="space-y-1.5">
        <Label>{{ t('operators.propUdp') }}</Label>
        <Select :model-value="params.udp" @update:model-value="patch({ udp: String($event || 'keep') as 'keep' | 'true' | 'false' })">
          <SelectTrigger size="sm" data-testid="set-prop-udp">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="keep">{{ t('operators.triKeep') }}</SelectItem>
            <SelectItem value="true">{{ t('operators.triEnable') }}</SelectItem>
            <SelectItem value="false">{{ t('operators.triDisable') }}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="space-y-1.5">
        <Label>{{ t('operators.propTfo') }}</Label>
        <Select :model-value="params.tfo" @update:model-value="patch({ tfo: String($event || 'keep') as 'keep' | 'true' | 'false' })">
          <SelectTrigger size="sm" data-testid="set-prop-tfo">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="keep">{{ t('operators.triKeep') }}</SelectItem>
            <SelectItem value="true">{{ t('operators.triEnable') }}</SelectItem>
            <SelectItem value="false">{{ t('operators.triDisable') }}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="space-y-1.5">
        <Label>{{ t('operators.propSkipCertVerify') }}</Label>
        <Select
          :model-value="params.skipCertVerify"
          @update:model-value="patch({ skipCertVerify: String($event || 'keep') as 'keep' | 'true' | 'false' })"
        >
          <SelectTrigger size="sm" data-testid="set-prop-scv">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="keep">{{ t('operators.triKeep') }}</SelectItem>
            <SelectItem value="true">{{ t('operators.triEnable') }}</SelectItem>
            <SelectItem value="false">{{ t('operators.triDisable') }}</SelectItem>
          </SelectContent>
        </Select>
      </div>
    </div>

    <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
      <div class="space-y-1.5">
        <Label>{{ t('operators.propDialerProxy') }}</Label>
        <Input size="sm"
          :disabled="params.clearDialerProxy"
          :model-value="params.dialerProxy"
          :placeholder="t('operators.propDialerProxyPlaceholder')"
          data-testid="set-prop-dialer"
          @update:model-value="patch({ dialerProxy: String($event ?? '') })"
        />
        <label class="inline-flex items-center gap-2 text-xs text-fg-muted cursor-pointer pt-0.5">
          <input
            :checked="params.clearDialerProxy"
            class="h-3.5 w-3.5 rounded-sm border-line accent-accent"
            type="checkbox"
            @change="patch({ clearDialerProxy: ($event.target as HTMLInputElement).checked })"
          />
          <span>{{ t('operators.propClearDialerProxy') }}</span>
        </label>
      </div>

      <div class="space-y-1.5">
        <Label>{{ t('operators.propInterfaceName') }}</Label>
        <Input size="sm"
          :model-value="params.interfaceName"
          :placeholder="t('operators.propInterfaceNamePlaceholder')"
          data-testid="set-prop-interface"
          @update:model-value="patch({ interfaceName: String($event ?? '') })"
        />
      </div>

      <div class="space-y-1.5">
        <Label>{{ t('operators.propIpVersion') }}</Label>
        <Select
          :model-value="params.ipVersion || '__keep__'"
          @update:model-value="
            patch({
              ipVersion: (String($event ?? '') === '__keep__' ? '' : String($event ?? '')) as OperatorSetPropertyParams['ipVersion'],
            })
          "
        >
          <SelectTrigger size="sm" data-testid="set-prop-ip-version">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="__keep__">{{ t('operators.triKeep') }}</SelectItem>
            <SelectItem value="dual">dual</SelectItem>
            <SelectItem value="ipv4">ipv4</SelectItem>
            <SelectItem value="ipv6">ipv6</SelectItem>
            <SelectItem value="ipv4-prefer">ipv4-prefer</SelectItem>
            <SelectItem value="ipv6-prefer">ipv6-prefer</SelectItem>
          </SelectContent>
        </Select>
      </div>
    </div>

    <div class="rounded-md border border-line bg-inset/40">
      <div class="flex items-center justify-between px-3 py-2">
        <button
          class="inline-flex items-center gap-1.5 text-xs font-medium text-fg hover:text-fg transition-colors cursor-pointer"
          type="button"
          @click="showScope = !showScope"
        >
          <ChevronRight :class="{ 'rotate-90': showScope }" class="h-3.5 w-3.5 text-fg-muted transition-transform" />
          <span>{{ t('operators.propScopeTitle') }}</span>
        </button>
        <Switch
          :model-value="params.match.enabled"
          @update:model-value="
            (val) => {
              patchMatch({ enabled: val });
              if (val) showScope = true;
            }
          "
        />
      </div>
      <div v-if="showScope" class="border-t border-line p-3 space-y-3">
        <div class="space-y-1.5">
          <Label>{{ t('operators.propScopePattern') }}</Label>
          <Input size="sm"
            :model-value="params.match.pattern"
            :placeholder="t('operators.propScopePatternPlaceholder')"
            class="font-mono"
            @update:model-value="patchMatch({ pattern: String($event ?? '') })"
          />
        </div>
        <div class="space-y-1.5">
          <span class="block text-xs text-fg-muted">{{ t('operators.protocolLimit') }}</span>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="proto in commonProtocols"
              :key="proto"
              :class="
                params.match.protocols.includes(proto)
                  ? 'border-line-strong bg-active font-medium text-fg'
                  : 'border-line bg-transparent text-fg-muted hover:text-fg'
              "
              class="h-5 inline-flex items-center justify-center rounded-sm border px-2 text-xs font-mono transition-colors cursor-pointer"
              type="button"
              @click="toggleMatchList('protocols', proto)"
            >
              {{ proto }}
            </button>
          </div>
        </div>
        <div class="space-y-1.5">
          <span class="block text-xs text-fg-muted">{{ t('operators.regionLimit') }}</span>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="rg in commonRegions"
              :key="rg"
              :class="
                params.match.regions.includes(rg)
                  ? 'border-line-strong bg-active font-medium text-fg'
                  : 'border-line bg-transparent text-fg-muted hover:text-fg'
              "
              class="h-5 inline-flex items-center justify-center rounded-sm border px-2 text-xs transition-colors cursor-pointer"
              type="button"
              @click="toggleMatchList('regions', rg)"
            >
              {{ regionLabel(rg) }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
