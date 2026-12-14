import type { ComponentPublicInstance, Ref } from 'vue';

export function bindElementRef<T extends Element>(target: Ref<T | null>) {
  return (el: Element | ComponentPublicInstance | null) => {
    target.value = el && '$el' in el ? (el.$el as T | null) : (el as T | null);
  };
}
