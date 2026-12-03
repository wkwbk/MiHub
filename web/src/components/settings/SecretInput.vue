<script setup lang="ts">
import { ref } from 'vue';
import { Eye, EyeOff } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Input } from '@/components/ui/input/index.js';
import SettingHelpTip from './SettingHelpTip.vue';

withDefaults(
  defineProps<{
    modelValue?: string;
    label?: string;
    placeholder?: string;
    hint?: string;
    ariaLabel?: string;
    inputId?: string;
  }>(),
  {
    modelValue: '',
    label: '',
    placeholder: '',
    hint: '',
    ariaLabel: '',
    inputId: undefined,
  },
);

defineEmits<{
  'update:modelValue': [value: string];
}>();

const { t } = useI18n();
const visible = ref(false);
</script>

<template>
  <div>
    <div v-if="label || hint || $slots.labelAction" class="flex items-center justify-between gap-2 mb-1.5">
      <div class="flex items-center gap-1 min-w-0">
        <label v-if="label" :for="inputId" class="block text-xs font-medium text-fg-muted">{{ label }}</label>
        <SettingHelpTip v-if="hint" :content="hint" />
      </div>
      <slot name="labelAction" />
    </div>
    <div class="relative">
      <Input
        :id="inputId"
        :aria-label="ariaLabel || label || undefined"
        :model-value="modelValue"
        :placeholder="placeholder"
        :type="visible ? 'text' : 'password'"
        autocomplete="off"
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
