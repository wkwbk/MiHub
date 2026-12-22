export interface SegmentedControlOption {
  value: string;
  label: string;
  disabled?: boolean;
  testId?: string;
  ariaLabel?: string;
  title?: string;
}

export { default as SegmentedControl } from './SegmentedControl.vue';
