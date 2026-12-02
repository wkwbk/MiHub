import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import AdminPasswordCard from '@/components/settings/sections/AdminPasswordCard.vue';
import { createI18n } from '@/i18n/index.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';

const { mockRequest, mockShowToast } = vi.hoisted(() => ({
  mockRequest: vi.fn(),
  mockShowToast: vi.fn(),
}));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => mockRequest(...args),
}));

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({
    showToast: mockShowToast,
  }),
}));

function mountCard(locale = 'zh-CN') {
  const pinia = createPinia();
  setActivePinia(pinia);
  return mount(AdminPasswordCard, {
    global: {
      plugins: [pinia, createI18n({ initialLocale: locale })],
    },
  });
}

describe('AdminPasswordCard', () => {
  beforeEach(() => {
    mockRequest.mockReset();
    mockShowToast.mockReset();
  });

  it('validates empty fields, short password, and mismatched confirmation without calling API', async () => {
    const wrapper = mountCard('zh-CN');

    // Empty submit
    await wrapper.get('form').trigger('submit');
    expect(mockRequest).not.toHaveBeenCalled();
    expect(mockShowToast).toHaveBeenLastCalledWith('请完整填写当前密码与新密码', 'error');

    // Short new password
    await wrapper.get('[data-testid="admin-password-current"]').setValue('old-pass-123');
    await wrapper.get('[data-testid="admin-password-new"]').setValue('short');
    await wrapper.get('[data-testid="admin-password-confirm"]').setValue('short');
    await wrapper.get('form').trigger('submit');
    expect(mockRequest).not.toHaveBeenCalled();
    expect(mockShowToast).toHaveBeenLastCalledWith('新密码长度至少为 8 位', 'error');

    // Mismatched confirmation
    await wrapper.get('[data-testid="admin-password-new"]').setValue('new-strong-123');
    await wrapper.get('[data-testid="admin-password-confirm"]').setValue('different-456');
    await wrapper.get('form').trigger('submit');
    expect(mockRequest).not.toHaveBeenCalled();
    expect(mockShowToast).toHaveBeenLastCalledWith('两次输入的新密码不一致', 'error');
  });

  it('posts to /api/auth/password, clears fields, and shows success toast', async () => {
    mockRequest.mockResolvedValueOnce({ success: true });
    const wrapper = mountCard('en-US');

    expect(wrapper.text()).toContain('Change admin password');
    expect(wrapper.text()).not.toContain('systemSettings.');

    await wrapper.get('[data-testid="admin-password-current"]').setValue('old-pass-123');
    await wrapper.get('[data-testid="admin-password-new"]').setValue('new-strong-123');
    await wrapper.get('[data-testid="admin-password-confirm"]').setValue('new-strong-123');
    await wrapper.get('form').trigger('submit');
    await flushPromises();

    expect(mockRequest).toHaveBeenCalledTimes(1);
    expect(mockRequest).toHaveBeenCalledWith(API_ENDPOINTS.AUTH_PASSWORD, {
      method: 'POST',
      body: JSON.stringify({
        currentPassword: 'old-pass-123',
        newPassword: 'new-strong-123',
      }),
    });
    expect(mockShowToast).toHaveBeenLastCalledWith(
      'Admin password updated. Other sessions have been signed out.',
      'success',
    );
    expect(wrapper.get('[data-testid="admin-password-current"]').element.value).toBe('');
    expect(wrapper.get('[data-testid="admin-password-new"]').element.value).toBe('');
    expect(wrapper.get('[data-testid="admin-password-confirm"]').element.value).toBe('');
  });

  it('surfaces backend error messages when update fails', async () => {
    mockRequest.mockRejectedValueOnce(new Error('当前管理员密码错误'));
    const wrapper = mountCard('zh-CN');

    await wrapper.get('[data-testid="admin-password-current"]').setValue('wrong-current');
    await wrapper.get('[data-testid="admin-password-new"]').setValue('new-strong-123');
    await wrapper.get('[data-testid="admin-password-confirm"]').setValue('new-strong-123');
    await wrapper.get('form').trigger('submit');
    await flushPromises();

    expect(mockShowToast).toHaveBeenLastCalledWith('当前管理员密码错误', 'error');
    expect(wrapper.get('[data-testid="admin-password-current"]').element.value).toBe('wrong-current');
  });
});
