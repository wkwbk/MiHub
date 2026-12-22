<script lang="ts" setup>
import { computed, ref } from 'vue';
import { useI18n } from '@/i18n/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Badge } from '@/components/ui/badge/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const { t } = useI18n();

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const dnsModeOptions = computed(() => [
  { value: 'clean', label: t('settings.dnsModeClean') },
  { value: 'polluted', label: t('settings.dnsModePolluted') },
]);

const dnsModeModel = computed({
  get: () => (props.settings.dnsMode === 'polluted' ? 'polluted' : 'clean'),
  set: (value: string) => {
    emit('update:settings', {
      ...props.settings,
      dnsMode: value === 'polluted' ? 'polluted' : 'clean',
    });
  },
});

const inputValue = computed({
  get() {
    return props.settings.customDnsOverride || '';
  },
  set(value: string) {
    emit('update:settings', {
      ...props.settings,
      customDnsOverride: value,
    });
  },
});

const jsonError = ref('');
let validateSeq = 0;

function detectFormat(raw: string): 'json' | 'yaml' {
  if (/^\s*\{/.test(raw)) return 'json';
  return 'yaml';
}

async function validateInput(): Promise<void> {
  const seq = ++validateSeq;
  const raw = inputValue.value.trim();
  if (!raw) {
    jsonError.value = '';
    return;
  }
  const format = detectFormat(raw);
  try {
    let parsed: unknown;
    if (format === 'json') {
      parsed = JSON.parse(raw);
    } else {
      const yaml = await import('js-yaml');
      if (seq !== validateSeq) return;
      parsed = yaml.load(raw);
    }
    if (seq !== validateSeq) return;
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      jsonError.value = t('settings.dnsOverrideInvalidObject');
    } else {
      jsonError.value = '';
    }
  } catch {
    if (seq !== validateSeq) return;
    jsonError.value = format === 'json' ? t('settings.dnsOverrideInvalidJson') : t('settings.dnsOverrideInvalidYaml');
  }
}

const hasValue = computed(() => inputValue.value.trim().length > 0);
</script>

<template>
  <div class="space-y-4">
    <div>
      <label class="mb-1.5 block text-xs font-medium uppercase tracking-wider text-fg-muted">
        {{ t('settings.dnsModeLabel') }}
      </label>
      <Select v-model="dnsModeModel">
        <SelectTrigger size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="opt in dnsModeOptions" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <div>
      <div class="mb-2 flex items-center justify-between gap-2">
        <div class="flex items-center gap-1.5">
          <label class="block text-xs font-medium uppercase tracking-wider text-fg-muted">
            {{ t('settings.dnsOverrideLabel') }}
          </label>
          <SettingHelpTip :content="t('settings.dnsOverrideHint')" />
        </div>
        <Badge v-if="hasValue" size="md" variant="success">
          {{ t('settings.dnsOverrideActive') }}
        </Badge>
      </div>
      <Textarea
        v-model="inputValue"
        :aria-invalid="Boolean(jsonError) ? 'true' : undefined"
        :class="Boolean(jsonError) && 'border-red-500/60 focus:border-red-500 focus:ring-1 focus:ring-red-500'"
        :placeholder="t('settings.dnsOverridePlaceholder')"
        class="px-3 py-2.5 font-mono text-xs leading-relaxed"
        rows="8"
        spellcheck="false"
        @blur="validateInput"
      />
      <p v-if="jsonError" class="mt-2 text-xs text-status-danger">
        {{ jsonError }}
      </p>
    </div>
  </div>
</template>
