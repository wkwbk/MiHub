<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, useSlots, watch } from 'vue';
import { AlertTriangle, Info } from '@lucide/vue';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { cn } from '@/lib/cn.js';
import { useI18n } from '@/i18n/index.js';

const props = withDefaults(
  defineProps<{
    content?: string;
    tone?: 'info' | 'warning';
    label?: string;
    align?: 'start' | 'center' | 'end';
    testId?: string;
    contentTestId?: string;
    contentClass?: string;
  }>(),
  {
    content: '',
    tone: 'info',
    label: '',
    align: 'start',
    testId: undefined,
    contentTestId: undefined,
    contentClass: undefined,
  },
);

const { t } = useI18n();
const slots = useSlots();

const hasContent = computed(() => Boolean(props.content) || Boolean(slots.default));
const ariaLabel = computed(() => props.label || t('settings.helpTipLabel'));

const open = ref(false);

const handleScroll = () => {
  open.value = false;
};

watch(open, (isOpen) => {
  if (typeof window === 'undefined') return;
  if (isOpen) {
    window.addEventListener('scroll', handleScroll, { capture: true, passive: true });
  } else {
    window.removeEventListener('scroll', handleScroll, { capture: true });
  }
});

onBeforeUnmount(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener('scroll', handleScroll, { capture: true });
  }
});
</script>

<template>
  <Popover v-if="hasContent" v-model:open="open">
    <PopoverTrigger as-child>
      <button
        :aria-label="ariaLabel"
        :class="
          tone === 'warning'
            ? 'text-amber-500/90 hover:bg-status-warning-bg hover:text-status-warning'
            : 'text-fg-subtle hover:bg-hover hover:text-fg'
        "
        :data-testid="testId"
        :title="ariaLabel"
        class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full transition-colors focus-visible:outline-hidden focus-visible:ring-1 focus-visible:ring-line-strong"
        type="button"
        @click.stop
      >
        <AlertTriangle v-if="tone === 'warning'" class="h-3.5 w-3.5" />
        <Info v-else class="h-3.5 w-3.5" />
      </button>
    </PopoverTrigger>
    <PopoverContent
      :align="align"
      :class="
        cn(
          'w-72 max-w-[calc(100vw-2rem)] p-3 text-xs leading-relaxed duration-100',
          tone === 'warning'
            ? 'popover-surface-warning border-status-warning-border text-status-warning'
            : 'text-fg-muted',
          contentClass,
        )
      "
      :data-testid="contentTestId"
    >
      <slot>{{ content }}</slot>
    </PopoverContent>
  </Popover>
</template>
