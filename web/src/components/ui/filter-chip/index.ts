import type { VariantProps } from 'class-variance-authority';
import { cva } from 'class-variance-authority';

export { default as FilterChip } from './FilterChip.vue';

export const filterChipVariants = cva(
  'inline-flex h-7 items-center gap-1.5 px-2.5 rounded-md border text-xs font-medium shrink-0 whitespace-nowrap transition-colors cursor-pointer disabled:pointer-events-none disabled:opacity-50',
  {
    variants: {
      variant: {
        default: '',
        subtle: '',
        ghost: 'border-transparent bg-transparent text-fg-subtle hover:bg-hover hover:text-fg',
      },
      active: {
        true: '',
        false: '',
      },
    },
    compoundVariants: [
      { variant: 'default', active: true, class: 'bg-active text-fg border-line-strong font-semibold' },
      { variant: 'default', active: false, class: 'bg-card-inner text-fg-muted border-line hover:text-fg hover:bg-hover' },
      { variant: 'subtle', active: true, class: 'bg-active text-fg border-line-strong font-semibold' },
      { variant: 'subtle', active: false, class: 'bg-transparent text-fg-muted border-line hover:text-fg hover:bg-hover' },
    ],
    defaultVariants: {
      variant: 'default',
      active: false,
    },
  },
);

export type FilterChipVariants = VariantProps<typeof filterChipVariants>;
