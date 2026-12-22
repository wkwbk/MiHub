import type { VariantProps } from 'class-variance-authority';
import { cva } from 'class-variance-authority';

export { default as Button } from './Button.vue';

export const buttonVariants = cva(
  'relative inline-flex items-center justify-center whitespace-nowrap rounded-md font-medium cursor-pointer overflow-hidden group tracking-normal shadow-none transition-colors duration-200 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:opacity-50 disabled:cursor-not-allowed',
  {
    variants: {
      variant: {
        default: 'bg-accent hover:opacity-90 text-accent-fg border border-accent font-semibold',
        primary: 'bg-accent hover:opacity-90 text-accent-fg border border-accent font-semibold',
        secondary:
          'bg-transparent hover:bg-hover hover:border-line-strong text-fg-muted hover:text-fg border border-line',
        destructive:
          'bg-transparent text-status-danger border border-line hover:bg-status-danger-bg hover:border-status-danger-border',
        danger:
          'bg-transparent text-status-danger border border-line hover:bg-status-danger-bg hover:border-status-danger-border',
        outline: 'bg-transparent hover:bg-hover hover:border-line-strong text-fg border border-line',
        ghost: 'bg-transparent border border-transparent hover:bg-hover text-fg-muted hover:text-fg',
        link: 'bg-transparent border border-transparent text-fg underline-offset-4 hover:underline',
      },
      size: {
        default: 'h-9 px-4 text-sm gap-2',
        xs: 'h-7 gap-1 px-2 text-xs',
        sm: 'h-8 px-3 text-xs gap-1.5',
        md: 'h-9 px-4 text-sm gap-2',
        lg: 'h-10 px-6 text-base gap-2',
        icon: 'size-9',
        'icon-xs': 'size-7',
        'icon-sm': 'size-8',
        'icon-lg': 'size-10',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  },
);

export type ButtonVariants = VariantProps<typeof buttonVariants>;
