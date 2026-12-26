import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { nextTick } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createI18n } from '@/i18n/index.js';
import NavActionGroup from '@/components/layout/NavActionGroup.vue';
import ThemeCustomizer from '@/components/layout/ThemeCustomizer.vue';
import { resetOverlayStack } from '@/components/ui/overlay-stack.js';
import { useThemeStore } from '@/stores/useThemeStore.js';

async function flushUi() {
  await flushPromises();
  await nextTick();
  await new Promise((resolve) => setTimeout(resolve, 10));
  await flushPromises();
  await nextTick();
}

describe('ThemeCustomizer control panel', () => {
  let pinia;
  const mountedWrappers = [];

  function trackMount(component, options = {}) {
    const wrapper = mount(component, options);
    mountedWrappers.push(wrapper);
    return wrapper;
  }

  beforeEach(() => {
    pinia = createPinia();
    setActivePinia(pinia);
    localStorage.clear();
    document.documentElement.className = '';
    document.documentElement.style.cssText = '';
    delete document.documentElement.dataset.cornerShape;
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop().unmount();
    }
    resetOverlayStack();
  });

  it('mounts trigger inside NavActionGroup', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/', component: { template: '<div />' } }],
    });
    await router.push('/');
    await router.isReady();

    const wrapper = trackMount(NavActionGroup, {
      props: { isLoggedIn: true },
      global: {
        plugins: [pinia, router, createI18n({ initialLocale: 'zh-CN' })],
      },
    });

    expect(wrapper.find('[data-testid="theme-customizer-trigger"]').exists()).toBe(true);
    expect(wrapper.find('button[aria-label="切换到暗色模式"]').exists()).toBe(false);
    expect(wrapper.find('button[aria-label="切换到亮色模式"]').exists()).toBe(false);
  });

  it('opens popover and updates base color, accent color, radius, curvature, mode, and DIY presets', async () => {
    const appI18n = createI18n({ initialLocale: 'zh-CN' });
    const store = useThemeStore();

    const wrapper = trackMount(ThemeCustomizer, {
      attachTo: document.body,
      global: {
        plugins: [pinia, appI18n],
      },
    });

    await wrapper.get('[data-testid="theme-customizer-trigger"]').trigger('click');
    await flushUi();

    const popover = document.body.querySelector('[data-testid="theme-customizer-popover"]');
    expect(popover).not.toBeNull();

    // Removed language section and removed 4 curvature options
    expect(popover.querySelector('[data-testid="theme-lang-en"]')).toBeNull();
    expect(popover.querySelector('[data-testid="theme-lang-zh"]')).toBeNull();
    expect(popover.querySelector('[data-testid="theme-curvature-super"]')).toBeNull();
    expect(popover.querySelector('[data-testid="theme-curvature-bevel"]')).toBeNull();
    expect(popover.querySelector('[data-testid="theme-curvature-scoop"]')).toBeNull();
    expect(popover.querySelector('[data-testid="theme-curvature-notch"]')).toBeNull();

    // Base color & Accent color sections are visible in non-custom modes and combine orthogonally
    expect(popover.querySelector('[data-testid="theme-base-section"]')).not.toBeNull();
    expect(popover.querySelector('[data-testid="theme-accent-section"]')).not.toBeNull();

    popover.querySelector('[data-testid="theme-base-slate"]').click();
    await flushUi();
    popover.querySelector('[data-testid="theme-accent-blue"]').click();
    await flushUi();
    expect(store.baseColor).toBe('slate');
    expect(store.accentColor).toBe('blue');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#ebf0f7');
    expect(document.documentElement.style.getPropertyValue('--accent')).toBe('#2563eb');

    // Radius scale
    popover.querySelector('[data-testid="theme-radius-1"]').click();
    await flushUi();
    expect(store.radiusScale).toBe(1);
    expect(document.documentElement.dataset.radiusScale).toBe('1');
    expect(document.documentElement.style.getPropertyValue('--mihub-radius-card-shell')).toBe('');

    // Curvature (site-wide, no scope selector)
    popover.querySelector('[data-testid="theme-curvature-squircle"]').click();
    await flushUi();
    expect(store.cornerShape).toBe('squircle');
    expect(document.documentElement.style.getPropertyValue('--mihub-corner-shape')).toBe('squircle');
    expect(popover.querySelector('[data-testid="theme-curvature-scope-cards"]')).toBeNull();

    // Theme mode -> custom opens DIY section and hides base/accent preset sections
    popover.querySelector('[data-testid="theme-mode-custom"]').click();
    await flushUi();
    expect(store.themeMode).toBe('custom');
    expect(popover.querySelector('[data-testid="theme-base-section"]')).toBeNull();
    expect(popover.querySelector('[data-testid="theme-accent-section"]')).toBeNull();
    expect(popover.querySelector('[data-testid="theme-diy-section"]')).not.toBeNull();

    // Apply DIY preset
    popover.querySelector('[data-testid="theme-diy-preset-ocean"]').click();
    await flushUi();
    expect(store.customColors.canvas).toBe('#0B1324');
    expect(document.documentElement.style.getPropertyValue('--canvas')).toBe('#0B1324');

    // DIY color hex input renders flat inside composite field without curved bottom border
    const cardInput = popover.querySelector('[data-testid="theme-diy-input-card"]');
    expect(cardInput).not.toBeNull();
    expect(cardInput.classList.contains('rounded-none')).toBe(true);
    expect(cardInput.classList.contains('border-b')).toBe(false);
    cardInput.value = '#223344';
    cardInput.dispatchEvent(new Event('input', { bubbles: true }));
    await flushUi();
    expect(store.customColors.card).toBe('#223344');

    // Reset DIY colors
    popover.querySelector('[data-testid="theme-diy-reset"]').click();
    await flushUi();
    expect(store.customColors.canvas).toBe('#0D1B15');
  });
});
