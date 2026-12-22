<script lang="ts" setup>
import { ref } from 'vue';
import { MoreHorizontal } from '@lucide/vue';
import { DropdownMenuContent as RekaDropdownMenuContent } from 'reka-ui';
import { cn } from '@/lib/cn.js';
import { t } from '@/i18n/index.js';
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from '@/components/ui/dropdown-menu/index.js';

withDefaults(
  defineProps<{
    teleportToBody?: boolean;
    menuWidthClass?: string;
    triggerClass?: string;
    ariaLabel?: string;
  }>(),
  {
    teleportToBody: true,
    menuWidthClass: 'w-36',
    triggerClass: 'h-8 w-8 border-line',
    ariaLabel: '',
  },
);

const isOpen = ref(false);

function closeMenu() {
  isOpen.value = false;
}
</script>

<template>
  <div class="relative shrink-0">
    <DropdownMenu v-model:open="isOpen">
      <DropdownMenuTrigger as-child>
        <button
          :aria-label="ariaLabel || t('actions.bulkActions')"
          :class="
            cn(
              'group inline-flex items-center justify-center rounded-md border bg-transparent text-fg-muted hover:text-fg hover:bg-hover hover:border-line-strong transition-colors',
              triggerClass,
            )
          "
          :title="ariaLabel || t('actions.bulkActions')"
          type="button"
          @click.stop
        >
          <MoreHorizontal class="h-4 w-4" />
        </button>
      </DropdownMenuTrigger>

      <DropdownMenuContent
        v-if="teleportToBody"
        :class="menuWidthClass"
        style="z-index: var(--z-modal-popover)"
        @click.stop
      >
        <slot :close="closeMenu" name="menu" />
      </DropdownMenuContent>
      <RekaDropdownMenuContent
        v-else
        :class="
          cn(
            'popover-surface text-fg min-w-32 max-h-(--reka-dropdown-menu-content-available-height) overflow-x-hidden overflow-y-auto rounded-lg p-1 outline-none',
            menuWidthClass,
          )
        "
        :collision-padding="8"
        :side-offset="6"
        align="end"
        data-corner="surface"
        style="z-index: var(--z-modal-popover)"
        @click.stop
      >
        <slot :close="closeMenu" name="menu" />
      </RekaDropdownMenuContent>
    </DropdownMenu>
  </div>
</template>
