import type { VariantProps } from 'class-variance-authority';
import { cva } from 'class-variance-authority';

export { default as Button } from './Button.vue';

export const buttonVariants = cva(
  'relative inline-flex items-center justify-center whitespace-nowrap rounded-md font-medium tap-effect cursor-pointer overflow-hidden group tracking-normal shadow-none transition-colors duration-200 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:opacity-50 disabled:cursor-not-allowed',
  {
    variants: {
      variant: {
        default: 'bg-accent hover:opacity-90 text-accent-fg border border-accent font-semibold',
        primary: 'bg-accent hover:opacity-90 text-accent-fg border border-accent font-semibold',
        secondary:
          'bg-transparent hover:bg-hover hover:border-line-strong text-fg-muted hover:text-fg border border-line',
        destructive:
          'bg-transparent hover:bg-red-500/10 text-red-500 dark:text-red-400 hover:text-red-400 dark:hover:text-red-300 border border-line hover:border-red-500/40',
        danger:
          'bg-transparent hover:bg-red-500/10 text-red-500 dark:text-red-400 hover:text-red-400 dark:hover:text-red-300 border border-line hover:border-red-500/40',
        outline: 'bg-transparent hover:bg-hover hover:border-line-strong text-fg border border-line',
        ghost: 'bg-transparent border border-transparent hover:bg-hover text-fg-muted hover:text-fg',
        link: 'bg-transparent border border-transparent text-fg underline-offset-4 hover:underline',
      },
      size: {
        default: 'px-4 py-2 text-sm gap-2',
        xs: 'h-6 gap-1 rounded-md px-2 text-xs',
        sm: 'px-3 py-1.5 text-xs gap-1.5',
        md: 'px-4 py-2 text-sm gap-2',
        lg: 'px-6 py-2.5 text-base gap-2',
        icon: 'p-2',
        'icon-xs': 'size-6 rounded-md',
        'icon-sm': 'p-1.5',
        'icon-lg': 'p-3',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  },
);

export type ButtonVariants = VariantProps<typeof buttonVariants>;
