import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n } from '@/i18n/index.js';
import { bindPiniaQueryClient } from '@/lib/query-client.js';

export function createTestQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
}

export function mountWithPlugins(Component, options = {}) {
  const {
    locale = 'zh-CN',
    pinia: piniaOpt = true,
    queryClient: queryClientOpt = false,
    router = null,
    props = {},
    slots = {},
    attrs = {},
    provide = {},
    stubs = {},
    attachTo,
  } = options;

  const pinia = piniaOpt === true ? createPinia() : piniaOpt || null;
  if (pinia) {
    setActivePinia(pinia);
  }

  const queryClient = queryClientOpt === true ? createTestQueryClient() : queryClientOpt || null;
  if (pinia && queryClient) {
    bindPiniaQueryClient(pinia, queryClient);
  }

  const plugins = [];
  if (pinia) plugins.push(pinia);
  if (locale !== false) plugins.push(createI18n({ initialLocale: locale }));
  if (queryClient) plugins.push([VueQueryPlugin, { queryClient }]);
  if (router) plugins.push(router);

  const wrapper = mount(Component, {
    ...(attachTo ? { attachTo } : {}),
    props,
    slots,
    attrs,
    global: {
      plugins,
      provide,
      stubs,
    },
  });

  return { wrapper, pinia, queryClient };
}
