import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import ResourceCollectionCard from '@/components/settings/ResourceCollectionCard.vue';
import { DIALOG_STUBS, TeleportStub } from '../helpers/stubs.js';
import { isPublicImageIcon, isUploadedPublicIcon, isValidPublicIconValue } from '@/core/domain/public-icon.js';
import { MAX_PUBLIC_ICON_BYTES, preparePublicIconBlob, PublicIconPrepareError } from '@/utils/icon-upload.js';
import { pickLocalFile } from '@/utils/import-file.js';
import { fetchPublicResource, savePublicResource, uploadPublicIcon } from '@/lib/api/resources.js';

vi.mock('@/stores/useToastStore.js', () => ({
  useToastStore: () => ({ showToast: vi.fn() }),
}));

vi.mock('@/composables/useConfirm.js', () => ({
  confirmAction: vi.fn().mockResolvedValue(true),
}));

vi.mock('@/utils/import-file.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    pickLocalFile: vi.fn(),
  };
});

vi.mock('@/lib/api/resources.js', () => ({
  fetchPublicResource: vi.fn(),
  savePublicResource: vi.fn(),
  initPublicResource: vi.fn(),
  uploadPublicIcon: vi.fn(),
}));

describe('public icon domain helpers & upload compression', () => {
  const origImage = globalThis.Image;
  const origCreateObjectURL = URL.createObjectURL;
  const origRevokeObjectURL = URL.revokeObjectURL;
  const origGetContext = HTMLCanvasElement.prototype.getContext;
  const origToBlob = HTMLCanvasElement.prototype.toBlob;

  let wrapper;

  beforeEach(() => {
    setActivePinia(createPinia());
    vi.clearAllMocks();
  });

  afterEach(() => {
    wrapper?.unmount();
    wrapper = undefined;
    document.body.innerHTML = '';
    globalThis.Image = origImage;
    URL.createObjectURL = origCreateObjectURL;
    URL.revokeObjectURL = origRevokeObjectURL;
    HTMLCanvasElement.prototype.getContext = origGetContext;
    HTMLCanvasElement.prototype.toBlob = origToBlob;
  });

  it('converges image/upload URL detection and allowlist validation', () => {
    expect(isPublicImageIcon('/api/public/icons/0123456789abcdef0123456789abcdef')).toBe(true);
    expect(isPublicImageIcon('https://example.com/icon.png')).toBe(true);
    expect(isPublicImageIcon('data:image/png;base64,AA==')).toBe(false);
    expect(isPublicImageIcon('//evil.com/icon.png')).toBe(false);
    expect(isPublicImageIcon('🚀')).toBe(false);

    expect(isUploadedPublicIcon('/api/public/icons/0123456789abcdef0123456789abcdef')).toBe(true);
    expect(isUploadedPublicIcon('data:image/png;base64,AA==')).toBe(false);
    expect(isUploadedPublicIcon('https://example.com/icon.png')).toBe(false);

    expect(isValidPublicIconValue('')).toBe(true);
    expect(isValidPublicIconValue('/icons/clients/singbox.webp')).toBe(true);
    expect(isValidPublicIconValue('/api/public/icons/0123456789abcdef0123456789abcdef')).toBe(true);
    expect(isValidPublicIconValue('https://example.com/a.png')).toBe(true);
    expect(isValidPublicIconValue('🚀')).toBe(true);
    expect(isValidPublicIconValue('data:image/png;base64,AA==')).toBe(false);
    expect(isValidPublicIconValue('javascript:alert(1)')).toBe(false);
    expect(isValidPublicIconValue('blob:https://example.com/123')).toBe(false);
    expect(isValidPublicIconValue('//evil.com/a.png')).toBe(false);
    expect(isValidPublicIconValue('/../secret')).toBe(false);
    expect(isValidPublicIconValue('x'.repeat(32))).toBe(false);
  });

  it('passes through valid SVG within size limit and rejects invalid MIME or oversized SVG', async () => {
    const svgFile = new File(['<svg xmlns="http://www.w3.org/2000/svg"></svg>'], 'logo.svg', {
      type: 'image/svg+xml',
    });
    const out = await preparePublicIconBlob(svgFile);
    expect(out).toBe(svgFile);

    const badFile = new File(['hello'], 'note.txt', { type: 'text/plain' });
    await expect(preparePublicIconBlob(badFile)).rejects.toMatchObject({
      name: 'PublicIconPrepareError',
      code: 'invalid_type',
    });

    const bigSvg = new File([new Uint8Array(MAX_PUBLIC_ICON_BYTES + 1)], 'huge.svg', {
      type: 'image/svg+xml',
    });
    await expect(preparePublicIconBlob(bigSvg)).rejects.toBeInstanceOf(PublicIconPrepareError);
  });

  it('resizes oversized raster images to <= 128x128 WebP via Canvas', async () => {
    URL.createObjectURL = vi.fn(() => 'blob:mock-icon');
    URL.revokeObjectURL = vi.fn();

    class MockImage {
      naturalWidth = 512;
      naturalHeight = 256;
      set src(_val) {
        queueMicrotask(() => this.onload?.());
      }
    }
    globalThis.Image = MockImage;

    const clearRect = vi.fn();
    const drawImage = vi.fn();
    HTMLCanvasElement.prototype.getContext = vi.fn(() => ({ clearRect, drawImage }));

    let capturedCanvasSize = { width: 0, height: 0 };
    HTMLCanvasElement.prototype.toBlob = vi.fn(function (cb, type) {
      capturedCanvasSize = { width: this.width, height: this.height };
      cb(new Blob(['webp-bytes'], { type }));
    });

    const pngFile = new File([new Uint8Array(32)], 'big.png', { type: 'image/png' });
    const compressed = await preparePublicIconBlob(pngFile);

    expect(capturedCanvasSize).toEqual({ width: 128, height: 64 });
    expect(drawImage).toHaveBeenCalledWith(expect.any(MockImage), 0, 0, 128, 64);
    expect(compressed.type).toBe('image/webp');
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:mock-icon');
  });

  it('ResourceCollectionCard previews selected icon locally without uploading until Save and revokes on Cancel', async () => {
    URL.createObjectURL = vi.fn(() => 'blob:preview-icon');
    URL.revokeObjectURL = vi.fn();

    fetchPublicResource.mockResolvedValue({
      success: true,
      data: { enabled: true, items: [] },
    });
    const hostedUrl = '/api/public/icons/0123456789abcdef0123456789abcdef';
    uploadPublicIcon.mockResolvedValue({
      success: true,
      data: {
        hash: '0123456789abcdef0123456789abcdef',
        url: hostedUrl,
        mime: 'image/svg+xml',
        size: 42,
      },
    });
    savePublicResource.mockImplementation(async (_ep, payload) => ({ success: true, data: payload }));

    const svgFile = new File(['<svg xmlns="http://www.w3.org/2000/svg"></svg>'], 'icon.svg', {
      type: 'image/svg+xml',
    });
    pickLocalFile.mockResolvedValue([svgFile]);

    wrapper = mount(ResourceCollectionCard, {
      props: {
        title: 'Clients',
        endpoint: '/api/clients',
        normalizeConfig: (raw) => ({
          enabled: raw?.enabled !== false,
          items: Array.isArray(raw?.items) ? raw.items : [],
        }),
        filterItem: () => true,
        createNewItem: () => ({ id: '', name: 'Demo', icon: '', enabled: true }),
        validateAndBuildItem: (item) => ({ item: { ...item, id: item.id || 'demo-1' } }),
        labels: {
          resetBtn: 'Reset',
          addBtn: 'Add',
          emptyText: 'Empty',
          addModalTitle: 'Add Item',
          editModalTitle: 'Edit Item',
          resetConfirmQuestion: 'Reset?',
          resetConfirmDesc: 'Desc',
          deleteConfirmQuestion: 'Delete?',
        },
      },
      global: {
        stubs: {
          ...DIALOG_STUBS,
          Teleport: TeleportStub,
        },
      },
    });

    await flushPromises();

    // 1. Select image -> preview locally, do NOT upload yet.
    const addBtn = wrapper.findAll('button').find((b) => b.text().trim() === 'Add');
    await addBtn.trigger('click');

    const uploadBtn = wrapper
      .findAll('button')
      .find((b) => b.text().includes('上传图片') || b.text().includes('Upload'));
    await uploadBtn.trigger('click');
    await flushPromises();

    expect(uploadPublicIcon).not.toHaveBeenCalled();
    expect(URL.createObjectURL).toHaveBeenCalledTimes(1);
    expect(wrapper.find('img').attributes('src')).toBe('blob:preview-icon');
    expect(wrapper.text()).toMatch(/当前使用本地图标|Using local icon/);

    // 2. Cancel -> revokes object URL and never calls uploadPublicIcon.
    const cancelBtn = wrapper.findAll('button').find((b) => b.text().trim() === '取消' || b.text().trim() === 'Cancel');
    await cancelBtn.trigger('click');
    await flushPromises();

    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:preview-icon');
    expect(uploadPublicIcon).not.toHaveBeenCalled();

    // 3. Re-open, select image again, and Save -> uploads once and persists hosted URL.
    await addBtn.trigger('click');
    const uploadBtn2 = wrapper
      .findAll('button')
      .find((b) => b.text().includes('上传图片') || b.text().includes('Upload'));
    await uploadBtn2.trigger('click');
    await flushPromises();

    const saveBtn = wrapper.findAll('button').find((b) => b.text().trim() === '保存' || b.text().trim() === 'Save');
    await saveBtn.trigger('click');
    await flushPromises();

    expect(uploadPublicIcon).toHaveBeenCalledTimes(1);
    expect(savePublicResource).toHaveBeenCalledWith(
      '/api/clients',
      expect.objectContaining({
        enabled: true,
        items: [expect.objectContaining({ id: 'demo-1', icon: hostedUrl })],
      }),
    );
  });
});
