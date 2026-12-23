<script lang="ts" setup>
import { ref } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/ui/popover/index.js';

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    title?: string;
    description?: string;
    confirmText?: string;
    cancelText?: string;
    variant?: 'danger' | 'primary';
    disabled?: boolean;
    triggerClass?: string;
  }>(),
  {
    title: '',
    description: '',
    confirmText: '',
    cancelText: '',
    variant: 'danger',
    disabled: false,
    triggerClass: 'inline-flex items-center',
  },
);

const emit = defineEmits<{
  confirm: [];
  cancel: [];
}>();

const isOpen = ref(false);

const closePopover = () => {
  isOpen.value = false;
};

const togglePopover = () => {
  if (props.disabled) return;
  isOpen.value = !isOpen.value;
};

const handleConfirm = () => {
  closePopover();
  emit('confirm');
};

const handleCancel = () => {
  closePopover();
  emit('cancel');
};
</script>

<template>
  <Popover v-model:open="isOpen" modal>
    <PopoverAnchor as-child>
      <div :class="triggerClass">
        <slot :is-open="isOpen" :toggle="togglePopover" name="trigger" />
      </div>
    </PopoverAnchor>

    <PopoverContent class="w-70 border-line-strong bg-surface p-3.5 shadow-xl" @click.stop>
      <p v-if="title" class="text-xs font-semibold text-fg">
        {{ title }}
      </p>
      <p v-if="description" class="mt-1 text-xs text-fg-muted leading-relaxed">
        {{ description }}
      </p>
      <div class="mt-3 flex items-center justify-end gap-2">
        <button
          class="h-7 inline-flex items-center justify-center px-2.5 text-xs rounded-md border border-line bg-transparent text-fg-muted hover:bg-hover hover:text-fg transition-colors"
          type="button"
          @click="handleCancel"
        >
          {{ cancelText || t('actions.cancel') }}
        </button>
        <button
          :class="
            variant === 'danger'
              ? 'bg-red-600 hover:bg-red-500 text-white'
              : 'bg-accent hover:opacity-90 text-accent-fg'
          "
          class="h-7 inline-flex items-center justify-center px-2.5 text-xs font-medium rounded-md transition-colors"
          data-testid="confirm-popover-confirm"
          type="button"
          @click="handleConfirm"
        >
          {{ confirmText || t('actions.confirm') }}
        </button>
      </div>
    </PopoverContent>
  </Popover>
</template>
