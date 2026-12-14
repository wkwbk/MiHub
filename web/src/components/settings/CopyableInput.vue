<script lang="ts" setup>
import { Check, Copy } from '@lucide/vue';
import { cn } from '@/lib/cn.js';
import { useI18n } from '@/i18n/index.js';
import SettingHelpTip from './SettingHelpTip.vue';

withDefaults(
  defineProps<{
    value?: string;
    label?: string;
    hint?: string;
    ariaLabel?: string;
    buttonText?: string;
    muted?: boolean;
    disabled?: boolean;
    copied?: boolean;
    inputTestId?: string;
    buttonTestId?: string;
    containerClass?: string;
    inputClass?: string;
    buttonClass?: string;
  }>(),
  {
    value: '',
    label: '',
    hint: '',
    ariaLabel: '',
    buttonText: '',
    muted: false,
    disabled: false,
    copied: false,
    inputTestId: undefined,
    buttonTestId: undefined,
    containerClass: '',
    inputClass: '',
    buttonClass: '',
  },
);

defineEmits<{
  copy: [];
}>();

const { t } = useI18n();
</script>

<template>
  <div>
    <div v-if="label || hint" class="flex items-center gap-1 mb-1.5">
      <label v-if="label" class="block text-xs font-medium text-fg-muted">{{ label }}</label>
      <SettingHelpTip v-if="hint" :content="hint" />
    </div>
    <div :class="cn('flex rounded-md shadow-none', containerClass)">
      <input
        :aria-label="ariaLabel || label || undefined"
        :class="
          cn(
            'flex-1 min-w-0 block w-full px-3 py-2 bg-inset border border-line rounded-l-md rounded-r-none font-mono text-xs',
            muted ? 'text-fg-muted' : 'text-fg',
            inputClass,
          )
        "
        :data-testid="inputTestId"
        :value="value"
        readonly
        type="text"
      />
      <button
        :aria-label="buttonText || t('actions.copy')"
        :class="
          cn(
            'inline-flex shrink-0 items-center justify-center gap-1.5 border border-l-0 border-line rounded-r-md rounded-l-none bg-transparent text-fg-muted hover:bg-hover hover:text-fg transition-colors focus-visible:outline-hidden disabled:opacity-45 disabled:pointer-events-none',
            buttonText ? 'whitespace-nowrap px-4 py-2 text-xs font-medium' : 'px-3.5 py-2',
            buttonClass,
          )
        "
        :data-testid="buttonTestId"
        :disabled="disabled"
        type="button"
        @click="$emit('copy')"
      >
        <template v-if="buttonText">
          <slot name="icon">
            <Check v-if="copied" class="h-3.5 w-3.5" />
          </slot>
          <span>{{ buttonText }}</span>
        </template>
        <Check v-else-if="copied" class="h-4 w-4 text-emerald-500" />
        <Copy v-else class="h-4 w-4" />
      </button>
    </div>
  </div>
</template>
