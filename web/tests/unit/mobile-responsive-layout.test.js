import { readFile } from 'node:fs/promises';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DOMWrapper, flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import InboundListTab from '@/components/agents/InboundListTab.vue';
import RoutingProfilesTab from '@/components/agents/RoutingProfilesTab.vue';
import UserListTab from '@/components/agents/UserListTab.vue';
import ManualNodePingModal from '@/components/modals/ManualNodePingModal.vue';

vi.mock('@/lib/http.js', () => ({
  APIError: class APIError extends Error {},
  request: vi.fn(async () => ({ success: true })),
}));

describe('mobile responsive layout regressions', () => {
  const mountedWrappers = [];

  beforeEach(() => {
    setActivePinia(createPinia());
  });

  afterEach(() => {
    while (mountedWrappers.length > 0) {
      mountedWrappers.pop()?.unmount();
    }
  });

  it('stacks InboundListTab filter selects in a 2-col grid and avoids flex-1 min-w-0 crushing siblings', () => {
    const wrapper = mount(InboundListTab, {
      props: {
        inbounds: [],
        workers: [{ id: 'w1', name: 'US-01', publicHost: '1.2.3.4', online: true }],
        filterWorkerId: '',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    const toolbar = wrapper.get('[data-testid="inbound-toolbar"]');
    expect(toolbar.classes()).toEqual(expect.arrayContaining(['flex', 'flex-col', 'lg:flex-row']));

    const children = toolbar.element.children;
    expect(children).toHaveLength(2);

    const leftFilterGroup = children[0];
    expect(leftFilterGroup.className).toContain('lg:flex-1');
    expect(leftFilterGroup.className).toContain('lg:min-w-0');
    expect(leftFilterGroup.className).not.toMatch(/(?:^|\s)flex-1(?:\s|$)/);

    const selectGrid = leftFilterGroup.querySelector('.grid.grid-cols-2');
    expect(selectGrid).not.toBeNull();
    for (const selectWrap of selectGrid.children) {
      expect(selectWrap.className).toContain('min-w-0');
      expect(selectWrap.className).not.toMatch(/(?:^|\s)w-(?:36|40)(?:\s|$)/);
      expect(selectWrap.className).not.toMatch(/(?:^|\s)shrink-0(?:\s|$)/);
    }

    const actionsGroup = children[1];
    expect(actionsGroup.className).toContain('grid-cols-2');
  });

  it('keeps RoutingProfilesTab sub-tabs scrollable single-line and prevents toolbar crushing', () => {
    const wrapper = mount(RoutingProfilesTab, {
      props: {
        profiles: [],
        workers: [],
        inbounds: [],
        balancers: [],
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    const subtabs = wrapper.get('[data-testid="routing-subtabs"]');
    expect(subtabs.classes()).toEqual(expect.arrayContaining(['overflow-x-auto', 'no-scrollbar', 'max-w-full']));
    expect(subtabs.element.parentElement?.classList.contains('sm:items-start')).toBe(true);

    const subtabButtons = subtabs.findAll('button');
    expect(subtabButtons).toHaveLength(3);
    for (const btn of subtabButtons) {
      expect(btn.classes()).toEqual(expect.arrayContaining(['whitespace-nowrap', 'shrink-0', 'data-[state=active]:bg-active']));
      expect(btn.classes()).not.toContain('data-[state=active]:bg-surface');
    }

    const toolbar = wrapper.get('[data-testid="routing-toolbar"]');
    expect(toolbar.classes()).toEqual(expect.arrayContaining(['flex', 'flex-col', 'lg:flex-row']));

    const children = toolbar.element.children;
    expect(children).toHaveLength(2);
    expect(children[0].className).not.toMatch(/(?:^|\s)flex-1(?:\s|$)/);
    expect(children[1].className).toContain('w-full');
  });

  it('stacks UserListTab toolbar cleanly on mobile without unprefixed flex-1 min-w-0 crushing', () => {
    const wrapper = mount(UserListTab, {
      props: {
        users: [],
        inbounds: [],
        workers: [],
        filterInboundId: 'inb-1',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    const toolbar = wrapper.get('[data-testid="user-toolbar"]');
    expect(toolbar.classes()).toEqual(expect.arrayContaining(['flex', 'flex-col', 'sm:flex-row']));

    const leftFilterGroup = toolbar.element.children[0];
    expect(leftFilterGroup.className).toContain('sm:flex-1');
    expect(leftFilterGroup.className).not.toMatch(/(?:^|\s)flex-1(?:\s|$)/);

    const ctaBtn = toolbar.element.children[1];
    expect(ctaBtn.className).toContain('w-full');
    expect(ctaBtn.className).toContain('sm:w-auto');
  });

  it('stacks agent probe sub-options in 1 column on narrow screens in ManualNodePingModal', async () => {
    const wrapper = mount(ManualNodePingModal, {
      attachTo: document.body,
      props: {
        show: true,
        pingMode: 'agent',
        agentProbeMode: 'geo',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    mountedWrappers.push(wrapper);

    await flushPromises();
    const body = new DOMWrapper(document.body);
    const probeButtons = body
      .findAll('button')
      .filter((b) => ['仅真实延迟', '+ 落地国家 / IP', '+ 下载测速'].some((label) => b.text().includes(label)));
    expect(probeButtons).toHaveLength(3);

    const gridEl = probeButtons[0].element.parentElement;
    expect(gridEl?.className).toContain('grid-cols-1');
    expect(gridEl?.className).toContain('sm:grid-cols-3');
  });

  it('applies site-wide mobile overflow & layout protections across shared primitives, Agent Hub, modals, and settings', async () => {
    const [
      agentHubView,
      tabs,
      tabsList,
      diagnosticsModal,
      routingModal,
      customPage,
      portalCustomPage,
      customPageEditorSection,
      basicSettings,
      advancedOptions,
    ] = await Promise.all([
      readFile('src/views/AgentHubView.vue', 'utf8'),
      readFile('src/components/ui/tabs/Tabs.vue', 'utf8'),
      readFile('src/components/ui/tabs/TabsList.vue', 'utf8'),
      readFile('src/components/agents/modals/DiagnosticsModal.vue', 'utf8'),
      readFile('src/components/agents/modals/RoutingProfileEditorModal.vue', 'utf8'),
      readFile('src/components/settings/sections/CustomPageSettings.vue', 'utf8'),
      readFile('src/components/settings/sections/PortalCustomPageSettings.vue', 'utf8'),
      readFile('src/components/settings/sections/custom-page/CustomPageEditorSection.vue', 'utf8'),
      readFile('src/components/settings/sections/BasicSettings.vue', 'utf8'),
      readFile('src/components/modals/SubscriptionEditModal/AdvancedOptions.vue', 'utf8'),
    ]);

    expect(agentHubView).toContain('variant="underline"');
    expect(agentHubView).toContain('flex flex-nowrap justify-start');
    expect(tabs).toContain('min-w-0 max-w-full');
    expect(tabsList).toContain('max-w-full overflow-x-auto no-scrollbar');
    expect(diagnosticsModal).toContain('w-full sm:w-48');
    expect(routingModal).toContain('max-h-64 overflow-auto');
    expect(customPage).toContain('CustomPageEditorSection');
    expect(portalCustomPage).toContain('CustomPageEditorSection');
    expect(customPageEditorSection).toContain('max-w-[calc(100vw-2rem)]');
    expect(basicSettings).not.toContain('class="sm:w-56 shrink-0"');
    expect(basicSettings).toContain('w-full xl:w-56 shrink-0');
    expect(advancedOptions).toContain('flex-col sm:flex-row sm:items-center gap-2');
  });

  it('stacks AgentHubView top bar and optimizes HostTelemetryBar metadata & carrier routes on mobile', async () => {
    const [workspaceTopBar, agentHubView, hostTelemetryBar] = await Promise.all([
      readFile('src/components/layout/WorkspaceTopBar.vue', 'utf8'),
      readFile('src/views/AgentHubView.vue', 'utf8'),
      readFile('src/components/agents/HostTelemetryBar.vue', 'utf8'),
    ]);

    expect(workspaceTopBar).toContain('stackActionsOnMobile');
    expect(workspaceTopBar).toContain('w-full md:w-auto justify-between md:justify-end');
    expect(agentHubView).toContain('<WorkspaceTopBar stack-actions-on-mobile>');
    expect(agentHubView).toContain(
      'basis-full md:basis-auto md:flex-1 min-w-0 items-center justify-between md:justify-start',
    );
    expect(agentHubView).toContain('relative basis-full md:basis-auto min-w-0 max-w-full md:flex-1 -mb-px');
    expect(hostTelemetryBar).toContain('flex w-full sm:w-auto items-center justify-between sm:justify-end');
    expect(hostTelemetryBar).toContain('hidden sm:inline text-fg-subtle');
    expect(hostTelemetryBar).toContain('divide-y divide-line/60');
  });

  it('pins the top nav bar to the viewport and keeps html overflow visible during modal scroll-lock', async () => {
    const [mainCssRaw, navBar] = await Promise.all([
      readFile('src/assets/main.css', 'utf8'),
      readFile('src/components/layout/NavBar.vue', 'utf8'),
    ]);
    const mainCss = mainCssRaw.replace(/\/\*[\s\S]*?\*\//g, '');
    const htmlBlock = mainCss.match(/\bhtml\s*\{[\s\S]*?\}/)?.[0] ?? '';
    const bodyBlock = mainCss.match(/\bbody\s*\{[\s\S]*?\}/)?.[0] ?? '';

    expect(htmlBlock).not.toMatch(/overflow(?:-x|-y)?\s*:/);
    expect(bodyBlock).toMatch(/overflow-x\s*:\s*clip/);
    expect(navBar).not.toContain('sticky top-0');
    expect(navBar).toContain('md:hidden fixed top-0 inset-x-0');
    expect(navBar).toContain('hidden md:block fixed top-0 inset-x-0');
    expect(navBar).toContain('<div aria-hidden="true" class="h-14 shrink-0" />');
  });
});
