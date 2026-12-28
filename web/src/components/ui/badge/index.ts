import type { VariantProps } from 'class-variance-authority';
import { cva } from 'class-variance-authority';

export { default as Badge } from './Badge.vue';

export const badgeVariants = cva(
  'inline-flex items-center shrink-0 whitespace-nowrap rounded-sm border font-medium tabular-nums select-none transition-colors',
  {
    variants: {
      variant: {
        default: 'border-line bg-transparent text-fg-muted',
        muted: 'border-line bg-inset text-fg-muted',
        solid: 'border-accent bg-accent text-accent-fg',
        success: 'border-status-success-border bg-status-success-bg text-status-success',
        warning: 'border-status-warning-border bg-status-warning-bg text-status-warning',
        danger: 'border-status-danger-border bg-status-danger-bg text-status-danger',
        info: 'border-sky-500/40 bg-sky-500/10 text-status-info',
        dashed: 'border-dashed border-line bg-transparent text-fg-muted',
        ghost: 'border-transparent bg-transparent text-fg-subtle',
      },
      size: {
        '2xs': 'h-4 gap-1 px-1.5 text-[10px] leading-none',
        xs: 'h-5 gap-1 px-1.5 text-[11px] leading-none',
        sm: 'h-5 gap-1 px-1.5 text-xs leading-none',
        md: 'h-6 gap-1.5 px-2 text-xs leading-none',
      },
      interactive: {
        true: 'cursor-pointer hover:bg-hover hover:text-fg',
        false: '',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'sm',
      interactive: false,
    },
  },
);

export type BadgeVariants = VariantProps<typeof badgeVariants>;
