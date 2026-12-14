<script lang="ts" setup>
import { computed, ref } from 'vue';
import { Eye, EyeOff } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Input } from '@/components/ui/input/index.js';
import SettingHelpTip from './SettingHelpTip.vue';

const props = withDefaults(
  defineProps<{
    modelValue?: string;
    label?: string;
    placeholder?: string;
    hint?: string;
    ariaLabel?: string;
    inputId?: string;
    saved?: boolean;
    statusText?: string;
    statusTestId?: string;
    clearable?: boolean;
    clearing?: boolean;
    clearDisabled?: boolean;
    clearTestId?: string;
    inputTestId?: string;
    autocomplete?: string;
  }>(),
  {
    modelValue: '',
    label: '',
    placeholder: '',
    hint: '',
    ariaLabel: '',
    inputId: undefined,
    saved: false,
    statusText: '',
    statusTestId: undefined,
    clearable: false,
    clearing: false,
    clearDisabled: false,
    clearTestId: undefined,
    inputTestId: undefined,
    autocomplete: 'off',
  },
);

defineEmits<{
  'update:modelValue': [value: string];
  'toggle-clear': [];
}>();

const { t } = useI18n();
const visible = ref(false);

const resolvedStatusText = computed(() => {
  if (props.statusText) return props.statusText;
  if (props.saved && !props.clearing) return t('settings.secretSaved');
  return '';
});
</script>

<template>
  <div>
    <div
      v-if="label || hint || resolvedStatusText || clearable || $slots.labelAction"
      class="flex min-h-5 items-center justify-between gap-2 mb-1.5"
    >
      <div class="flex items-center gap-1 min-w-0">
        <label
          v-if="label"
          :for="inputId"
          class="inline-flex items-center text-xs font-medium leading-none text-fg-muted"
        >
          {{ label }}
        </label>
        <SettingHelpTip v-if="hint" :content="hint" />
      </div>
      <div v-if="resolvedStatusText || clearable || $slots.labelAction" class="flex items-center gap-1.5 shrink-0">
        <span
          v-if="resolvedStatusText"
          :data-testid="statusTestId"
          class="inline-flex h-5 shrink-0 items-center gap-1.5 rounded-md border border-status-success-border bg-status-success-bg px-2 text-[11px] font-medium leading-none text-status-success"
        >
          <span class="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500" />
          <span>{{ resolvedStatusText }}</span>
        </span>
        <button
          v-if="clearable"
          :class="
            clearing
              ? 'border-status-danger-border bg-status-danger-bg text-status-danger hover:opacity-85'
              : 'border-line bg-transparent text-fg-muted hover:border-status-danger-border hover:bg-status-danger-bg hover:text-status-danger'
          "
          :data-testid="clearTestId"
          :disabled="clearDisabled"
          class="inline-flex h-5 shrink-0 items-center rounded-md border px-2 text-[11px] font-medium leading-none transition-colors disabled:opacity-50"
          type="button"
          @click="$emit('toggle-clear')"
        >
          {{ clearing ? t('settings.secretUndoClear') : t('settings.secretClearAction') }}
        </button>
        <slot name="labelAction" />
      </div>
    </div>
    <div class="relative">
      <Input
        :id="inputId"
        :aria-label="ariaLabel || label || undefined"
        :autocomplete="autocomplete"
        :data-testid="inputTestId"
        :model-value="modelValue"
        :placeholder="placeholder"
        :type="visible ? 'text' : 'password'"
        class="pr-10 font-mono"
        @update:model-value="$emit('update:modelValue', String($event ?? ''))"
      />
      <button
        :aria-label="visible ? t('actions.hide') : t('actions.show')"
        class="absolute right-2 top-1/2 -translate-y-1/2 p-1 text-fg-muted hover:text-fg transition-colors"
        type="button"
        @click="visible = !visible"
      >
        <EyeOff v-if="visible" class="h-4 w-4" />
        <Eye v-else class="h-4 w-4" />
      </button>
    </div>
    <slot name="extra" />
  </div>
</template>
