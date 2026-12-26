import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick, onMounted, ref } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createI18n } from '@/i18n/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingsSidebar from '@/components/settings/SettingsSidebar.vue';
import GlobalSettings from '@/components/settings/sections/GlobalSettings.vue';
import NavActionGroup from '@/components/layout/NavActionGroup.vue';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { DEFAULT_SETTINGS } from '@/constants/default-settings.js';
import { useAgentStore } from '@/stores/useAgentStore.js';
import { resetOverlayStack } from '@/components/ui/overlay-stack.js';
import { useHorizontalScrollFade } from '@/composables/useHorizontalScrollFade.js';
import { useScrollableTabs } from '@/composables/useScrollableTabs.js';

async function flushUi() {
  await flushPromises();
  await nextTick();
  await new Promise((resolve) => setTimeout(resolve, 10));
  await flushPromises();
  await nextTick();
}

describe('Mobile layout polish', () => {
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
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop().unmount();
    }
    delete window.__MIHUB_DESKTOP__;
    resetOverlayStack();
    document.body.innerHTML = '';
    vi.restoreAllMocks();
  });

  describe('SettingCard mobile header alignment', () => {
    it('uses horizontal flex-wrap layout instead of flex-col in both default and noMargin modes', () => {
      const defaultWrapper = trackMount(SettingCard, {
        props: { title: '云端备份与恢复' },
        slots: { actions: '<button type="button">开关</button>', default: '<div>内容</div>' },
        global: { plugins: [createI18n({ initialLocale: 'zh-CN' })] },
      });

      const trayHeader = defaultWrapper.find('.bezel-card-tray-top');
      expect(trayHeader.exists()).toBe(true);
      expect(trayHeader.classes()).toContain('flex-wrap');
      expect(trayHeader.classes()).not.toContain('flex-col');

      const noMarginWrapper = trackMount(SettingCard, {
        props: { title: '客户端管理', noMargin: true },
        slots: { actions: '<button type="button">开关</button>' },
        global: { plugins: [createI18n({ initialLocale: 'zh-CN' })] },
      });

      const innerHeader = noMarginWrapper.find('.bezel-card-inner');
      expect(innerHeader.exists()).toBe(true);
      expect(innerHeader.classes()).toContain('flex-wrap');
      expect(innerHeader.classes()).toContain('justify-between');
      expect(innerHeader.classes()).not.toContain('flex-col');
    });
  });

  describe('useHorizontalScrollFade scroll listener', () => {
    it('updates canScrollLeft and canScrollRight on scroll events and removes listener on unmount', async () => {
      let exposed;
      const TestHost = defineComponent({
        setup() {
          exposed = useHorizontalScrollFade({ threshold: 2 });
          return { setScrollRef: exposed.scrollRef };
        },
        template: '<div ref="setScrollRef" />',
      });

      const wrapper = trackMount(TestHost);
      const el = wrapper.element;

      Object.defineProperty(el, 'scrollWidth', { value: 400, configurable: true });
      Object.defineProperty(el, 'clientWidth', { value: 180, configurable: true });
      let currentScrollLeft = 0;
      Object.defineProperty(el, 'scrollLeft', {
        get: () => currentScrollLeft,
        set: (val) => {
          currentScrollLeft = val;
        },
        configurable: true,
      });

      const removeSpy = vi.spyOn(el, 'removeEventListener');

      exposed.updateScrollFade();
      expect(exposed.canScrollLeft.value).toBe(false);
      expect(exposed.canScrollRight.value).toBe(true);

      currentScrollLeft = 100;
      el.dispatchEvent(new Event('scroll'));
      await flushUi();
      expect(exposed.canScrollLeft.value).toBe(true);
      expect(exposed.canScrollRight.value).toBe(true);

      currentScrollLeft = 220;
      el.dispatchEvent(new Event('scroll'));
      await flushUi();
      expect(exposed.canScrollLeft.value).toBe(true);
      expect(exposed.canScrollRight.value).toBe(false);

      wrapper.unmount();
      expect(removeSpy).toHaveBeenCalledWith('scroll', expect.any(Function));
    });
  });

  describe('SettingsSidebar active tab centering', () => {
    it('centers an off-screen activeTab on mount when overflow exists and when activeTab changes', async () => {
      let scrollToCalls = [];
      const activeTab = ref('system');

      const ScrollableTabsHost = defineComponent({
        setup() {
          const { wrapperRef } = useScrollableTabs(activeTab);
          const tablistRef = ref(null);
          const basicRef = ref(null);
          const systemRef = ref(null);

          onMounted(() => {
            const tablist = tablistRef.value;
            let currentScrollLeft = 0;
            Object.defineProperty(tablist, 'scrollWidth', { value: 600, configurable: true });
            Object.defineProperty(tablist, 'clientWidth', { value: 240, configurable: true });
            Object.defineProperty(tablist, 'scrollLeft', {
              get: () => currentScrollLeft,
              set: (val) => {
                currentScrollLeft = val;
              },
              configurable: true,
            });
            tablist.getBoundingClientRect = () => ({ left: 0, width: 240, right: 240, top: 0, bottom: 32, height: 32 });
            tablist.scrollTo = vi.fn(({ left, behavior }) => {
              scrollToCalls.push({ left, behavior });
              currentScrollLeft = left;
            });
            basicRef.value.getBoundingClientRect = () => ({
              left: 10 - currentScrollLeft,
              width: 80,
              right: 90 - currentScrollLeft,
              top: 0,
              bottom: 28,
              height: 28,
            });
            systemRef.value.getBoundingClientRect = () => ({
              left: 480 - currentScrollLeft,
              width: 80,
              right: 560 - currentScrollLeft,
              top: 0,
              bottom: 28,
              height: 28,
            });
          });

          return { wrapperRef, tablistRef, basicRef, systemRef };
        },
        template: `
          <div ref="wrapperRef">
            <div ref="tablistRef" role="tablist" data-slot="tabs-list">
              <button ref="basicRef" role="tab" data-mobile-tab="basic" aria-selected="false">Basic</button>
              <button ref="systemRef" role="tab" data-mobile-tab="system" aria-selected="true">System</button>
            </div>
          </div>
        `,
      });

      trackMount(ScrollableTabsHost);
      await flushUi();
      expect(scrollToCalls.some((c) => c.left > 0 && c.behavior === 'auto')).toBe(true);

      scrollToCalls = [];
      activeTab.value = 'basic';
      await flushUi();
      expect(scrollToCalls.some((c) => c.behavior === 'smooth')).toBe(true);

      scrollToCalls = [];
      const sidebarWrapper = trackMount(SettingsSidebar, {
        props: { activeTab: 'basic' },
        global: {
          plugins: [createI18n({ initialLocale: 'zh-CN' })],
        },
      });
      expect(sidebarWrapper.find('.nav-track-fade-left').exists()).toBe(false);
      expect(sidebarWrapper.find('.nav-track-fade-right').exists()).toBe(false);
      const tablist = sidebarWrapper.find('[data-testid="settings-tablist"]').element;
      let currentScrollLeft = 0;
      Object.defineProperty(tablist, 'scrollWidth', { value: 600, configurable: true });
      Object.defineProperty(tablist, 'clientWidth', { value: 240, configurable: true });
      Object.defineProperty(tablist, 'scrollLeft', {
        get: () => currentScrollLeft,
        set: (val) => {
          currentScrollLeft = val;
        },
        configurable: true,
      });
      tablist.getBoundingClientRect = () => ({ left: 0, width: 240, right: 240, top: 0, bottom: 32, height: 32 });
      tablist.scrollTo = vi.fn(({ left, behavior }) => {
        scrollToCalls.push({ left, behavior });
        currentScrollLeft = left;
      });
      const systemTab = sidebarWrapper.find('[data-mobile-tab="system"]').element;
      systemTab.getBoundingClientRect = () => ({ left: 480, width: 80, right: 560, top: 0, bottom: 28, height: 28 });

      await sidebarWrapper.setProps({ activeTab: 'system' });
      await flushUi();
      expect(scrollToCalls.some((c) => c.left > 0 && c.behavior === 'smooth')).toBe(true);
    });
  });

  describe('NavActionGroup flat inline layout', () => {
    async function mountNavActionGroup(props = {}) {
      const router = createRouter({
        history: createMemoryHistory(),
        routes: [{ path: '/', component: { template: '<div />' } }],
      });
      await router.push('/panel/settings');
      await router.isReady();

      const i18n = createI18n({ initialLocale: 'zh-CN' });
      const wrapper = trackMount(NavActionGroup, {
        attachTo: document.body,
        props: {
          isLoggedIn: true,
          showExplore: true,
          showDivider: true,
          ...props,
        },
        global: {
          plugins: [pinia, router, i18n],
        },
      });
      return { wrapper, i18n };
    }

    it('keeps bezel-nav-track border on desktop/client while adding bezel-nav-track-mobile-plain only on web', async () => {
      const { wrapper } = await mountNavActionGroup();

      const webTrack = wrapper.find('.bezel-nav-track');
      expect(webTrack.exists()).toBe(true);
      expect(webTrack.classes()).toContain('bezel-nav-track-mobile-plain');
      expect(wrapper.find('[data-testid="nav-mobile-more-trigger"]').exists()).toBe(false);

      expect(wrapper.find('a[aria-label="公开页"]').exists()).toBe(true);
      expect(wrapper.find('[data-testid="version-update-notice-trigger"]').exists()).toBe(true);
      expect(wrapper.find('button[aria-label="切换到 English"]').exists()).toBe(true);
      expect(wrapper.find('[data-testid="theme-customizer-trigger"]').exists()).toBe(true);
      expect(wrapper.find('button[aria-label="切换到暗色模式"]').exists()).toBe(false);

      const logoutBtn = wrapper.get('button[aria-label="退出登录"]');
      await logoutBtn.trigger('click');
      expect(wrapper.emitted('logout')).toHaveLength(1);

      window.__MIHUB_DESKTOP__ = true;
      const { wrapper: desktopWrapper } = await mountNavActionGroup();
      const desktopTrack = desktopWrapper.find('.bezel-nav-track');
      expect(desktopTrack.exists()).toBe(true);
      expect(desktopTrack.classes()).not.toContain('bezel-nav-track-mobile-plain');
    });
  });

  describe('Sibling popover exclusivity on touch devices', () => {
    it('closes the previous popover when tapping a sibling popover trigger on touch and closes the second on outside tap', async () => {
      const Harness = defineComponent({
        components: { Popover, PopoverContent, PopoverTrigger },
        setup() {
          const openA = ref(false);
          const openB = ref(false);
          return { openA, openB };
        },
        template: `
          <div>
            <Popover v-model:open="openA">
              <PopoverTrigger as-child>
                <button data-testid="trigger-a" type="button">A</button>
              </PopoverTrigger>
              <PopoverContent data-testid="content-a">Popover A</PopoverContent>
            </Popover>

            <Popover v-model:open="openB">
              <PopoverTrigger as-child>
                <button data-testid="trigger-b" type="button">B</button>
              </PopoverTrigger>
              <PopoverContent data-testid="content-b">Popover B</PopoverContent>
            </Popover>
          </div>
        `,
      });

      const wrapper = trackMount(Harness, { attachTo: document.body });
      const triggerA = wrapper.get('[data-testid="trigger-a"]').element;
      const triggerB = wrapper.get('[data-testid="trigger-b"]').element;

      triggerA.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
      triggerA.click();
      await flushUi();

      expect(wrapper.vm.openA).toBe(true);
      expect(document.body.querySelector('[data-testid="content-a"]')).not.toBeNull();

      // Tap sibling trigger B while A is open (touch deferred outside-click scenario)
      triggerB.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
      triggerB.click();
      await flushUi();

      expect(wrapper.vm.openA).toBe(false);
      expect(wrapper.vm.openB).toBe(true);
      expect(document.body.querySelector('[data-testid="content-a"]')).toBeNull();
      expect(document.body.querySelector('[data-testid="content-b"]')).not.toBeNull();

      // Subsequent outside tap closes B cleanly
      document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' }));
      document.body.dispatchEvent(new MouseEvent('click', { bubbles: true }));
      await flushUi();

      expect(wrapper.vm.openB).toBe(false);
      expect(document.body.querySelector('[data-testid="content-b"]')).toBeNull();
    });
  });

  describe('GlobalSettings probe settings card', () => {
    it('does not render probe core readiness badge on the node probe settings card', () => {
      const agentStore = useAgentStore();
      agentStore.availableProbeCores = ['sing-box', 'xray', 'mihomo'];

      const wrapper = trackMount(GlobalSettings, {
        props: {
          settings: JSON.parse(JSON.stringify(DEFAULT_SETTINGS)),
        },
        global: {
          plugins: [pinia, createI18n({ initialLocale: 'zh-CN' })],
          stubs: {
            CoreManagerCard: true,
            OperatorChain: true,
            OperatorDiffModal: true,
          },
        },
      });

      const probeCard = wrapper
        .findAll('section.bezel-card')
        .find((section) => section.text().includes('节点检测与测速配置'));
      expect(probeCard).toBeDefined();
      expect(probeCard.find('.bezel-header-badge').exists()).toBe(false);
      expect(probeCard.text()).not.toContain('已就绪');
    });
  });
});
