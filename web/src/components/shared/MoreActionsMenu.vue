<script lang="ts" setup>
import { MoreHorizontal } from '@lucide/vue';
import { cn } from '@/lib/cn.js';
import { t } from '@/i18n/index.js';
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu/index.js';

withDefaults(
  defineProps<{
    menuWidthClass?: string;
    triggerClass?: string;
    triggerTestId?: string;
    ariaLabel?: string;
  }>(),
  {
    menuWidthClass: 'w-36',
    triggerClass: 'h-8 w-8 border-line',
    triggerTestId: '',
    ariaLabel: '',
  },
);
</script>

<template>
  <div class="relative shrink-0">
    <DropdownMenu>
      <DropdownMenuTrigger as-child>
        <button
          :aria-label="ariaLabel || t('actions.bulkActions')"
          :class="
            cn(
              'group inline-flex items-center justify-center rounded-md border bg-transparent text-fg-muted hover:text-fg hover:bg-hover hover:border-line-strong transition-colors',
              triggerClass,
            )
          "
          :data-testid="triggerTestId || undefined"
          :title="ariaLabel || t('actions.bulkActions')"
          type="button"
          @click.stop
        >
          <MoreHorizontal class="h-4 w-4" />
        </button>
      </DropdownMenuTrigger>

      <DropdownMenuContent :class="menuWidthClass" style="z-index: var(--z-modal-popover)" @click.stop>
        <slot name="menu" />
      </DropdownMenuContent>
    </DropdownMenu>
  </div>
</template>
