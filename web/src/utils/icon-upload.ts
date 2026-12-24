/**
 * 公开页图标上传前处理：校验格式与大小，并将位图等比缩放为 <= 128x128 的 WebP。
 */

export const MAX_PUBLIC_ICON_DIMENSION = 128;
export const MAX_PUBLIC_ICON_BYTES = 200 * 1024;
export const MAX_RAW_RASTER_ICON_BYTES = 5 * 1024 * 1024;

const ALLOWED_ICON_TYPES = new Set([
  'image/svg+xml',
  'image/png',
  'image/jpeg',
  'image/gif',
  'image/webp',
  'image/x-icon',
  'image/vnd.microsoft.icon',
]);

const PASSTHROUGH_ICON_TYPES = new Set([
  'image/svg+xml',
  'image/x-icon',
  'image/vnd.microsoft.icon',
]);

export type PublicIconPrepareErrorCode = 'invalid_type' | 'too_large' | 'process_failed';

export class PublicIconPrepareError extends Error {
  code: PublicIconPrepareErrorCode;

  constructor(code: PublicIconPrepareErrorCode) {
    super(code);
    this.name = 'PublicIconPrepareError';
    this.code = code;
  }
}

function loadImageElement(blob: Blob): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    if (typeof Image === 'undefined' || typeof URL === 'undefined' || typeof URL.createObjectURL !== 'function') {
      reject(new PublicIconPrepareError('process_failed'));
      return;
    }
    const objectUrl = URL.createObjectURL(blob);
    const img = new Image();
    img.onload = () => {
      URL.revokeObjectURL(objectUrl);
      resolve(img);
    };
    img.onerror = () => {
      URL.revokeObjectURL(objectUrl);
      reject(new PublicIconPrepareError('process_failed'));
    };
    img.src = objectUrl;
  });
}

function canvasToBlob(canvas: HTMLCanvasElement, mimeType: string, quality?: number): Promise<Blob | null> {
  return new Promise((resolve) => {
    canvas.toBlob((blob) => resolve(blob), mimeType, quality);
  });
}

function computeTargetDimensions(width: number, height: number): { width: number; height: number } {
  const safeW = Math.max(1, width);
  const safeH = Math.max(1, height);
  const maxSide = Math.max(safeW, safeH);
  if (maxSide <= MAX_PUBLIC_ICON_DIMENSION) {
    return { width: safeW, height: safeH };
  }
  const scale = MAX_PUBLIC_ICON_DIMENSION / maxSide;
  return {
    width: Math.max(1, Math.round(safeW * scale)),
    height: Math.max(1, Math.round(safeH * scale)),
  };
}

export async function preparePublicIconBlob(file: File): Promise<Blob> {
  const mime = String(file?.type || '').toLowerCase();
  if (!ALLOWED_ICON_TYPES.has(mime)) {
    throw new PublicIconPrepareError('invalid_type');
  }

  if (PASSTHROUGH_ICON_TYPES.has(mime)) {
    if (file.size > MAX_PUBLIC_ICON_BYTES) {
      throw new PublicIconPrepareError('too_large');
    }
    return file;
  }

  if (file.size > MAX_RAW_RASTER_ICON_BYTES) {
    throw new PublicIconPrepareError('too_large');
  }

  const img = await loadImageElement(file);
  const naturalW = img.naturalWidth || img.width;
  const naturalH = img.naturalHeight || img.height;
  if (!naturalW || !naturalH || typeof document === 'undefined') {
    throw new PublicIconPrepareError('process_failed');
  }

  const target = computeTargetDimensions(naturalW, naturalH);
  const canvas = document.createElement('canvas');
  canvas.width = target.width;
  canvas.height = target.height;

  const ctx = canvas.getContext('2d');
  if (!ctx) {
    throw new PublicIconPrepareError('process_failed');
  }
  ctx.clearRect(0, 0, target.width, target.height);
  ctx.drawImage(img, 0, 0, target.width, target.height);

  let compressed = await canvasToBlob(canvas, 'image/webp', 0.85);
  if (!compressed || compressed.type !== 'image/webp') {
    compressed = await canvasToBlob(canvas, 'image/png');
  }
  if (!compressed) {
    throw new PublicIconPrepareError('process_failed');
  }
  if (compressed.size > MAX_PUBLIC_ICON_BYTES) {
    throw new PublicIconPrepareError('too_large');
  }
  return compressed;
}
