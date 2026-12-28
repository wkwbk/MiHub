export const VIEWPORT_ORIGIN_TRANSITION_NAME = 'mihub-vt-viewport-origin';

export interface SnapshotPoint {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface ViewportOriginProbe {
  resolve: (root: HTMLElement, origin: { x: number; y: number }) => SnapshotPoint;
  cleanup: () => void;
}

let activeProbe: HTMLDivElement | null = null;

function roundCoord(value: number): number {
  return Math.round(value * 100) / 100;
}

function parseTranslate(transform: string | null | undefined): { x: number; y: number } | null {
  const value = transform?.trim();
  if (!value) return null;
  if (value === 'none') return { x: 0, y: 0 };
  if (typeof DOMMatrixReadOnly === 'function') {
    try {
      const matrix = new DOMMatrixReadOnly(value);
      return { x: matrix.m41, y: matrix.m42 };
    } catch {
      return null;
    }
  }
  const match = value.match(/^matrix(3d)?\(([^)]+)\)$/);
  if (!match) return null;
  const nums = match[2].split(',').map((part) => Number.parseFloat(part.trim()));
  const expected = match[1] ? 16 : 6;
  if (nums.length !== expected || nums.some((n) => !Number.isFinite(n))) return null;
  return match[1] ? { x: nums[12], y: nums[13] } : { x: nums[4], y: nums[5] };
}

export function cleanupViewportOriginProbe(): void {
  activeProbe?.remove();
  activeProbe = null;
}

/**
 * 移动端浏览器中 ::view-transition-new(root) 使用 Snapshot Containing Block 坐标系，
 * 而 clientX/clientY 属于 Layout Viewport 坐标系，两者可能相差一个顶部地址栏高度。
 * 通过挂载固定在视口 (0, 0) 的不可见探针并读取其 view-transition-group 偏移，
 * 将点击坐标与快照尺寸精确换算到 root 快照空间。
 */
export function mountViewportOriginProbe(): ViewportOriginProbe | null {
  cleanupViewportOriginProbe();
  if (typeof document === 'undefined' || !document.body) {
    return null;
  }

  const el = document.createElement('div');
  el.setAttribute('aria-hidden', 'true');
  el.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;pointer-events:none;';
  el.style.setProperty('view-transition-name', VIEWPORT_ORIGIN_TRANSITION_NAME);
  document.body.appendChild(el);
  activeProbe = el;

  return {
    resolve(root, origin) {
      let width = typeof window !== 'undefined' ? window.innerWidth || 0 : 0;
      let height = typeof window !== 'undefined' ? window.innerHeight || 0 : 0;
      if (typeof window === 'undefined' || typeof window.getComputedStyle !== 'function') {
        return { x: origin.x, y: origin.y, width, height };
      }

      const rootStyle = window.getComputedStyle(root, '::view-transition-group(root)');
      const rootW = Number.parseFloat(rootStyle?.width || '');
      const rootH = Number.parseFloat(rootStyle?.height || '');
      if (Number.isFinite(rootW) && rootW > 0) width = Math.max(width, rootW);
      if (Number.isFinite(rootH) && rootH > 0) height = Math.max(height, rootH);

      const probeStyle = window.getComputedStyle(root, `::view-transition-group(${VIEWPORT_ORIGIN_TRANSITION_NAME})`);
      const probeTranslate = parseTranslate(probeStyle?.transform);
      if (!probeTranslate) {
        return { x: origin.x, y: origin.y, width, height };
      }

      const rect = el.getBoundingClientRect();
      const rootTranslate = parseTranslate(rootStyle?.transform) ?? { x: 0, y: 0 };
      return {
        x: roundCoord(origin.x + (probeTranslate.x - rootTranslate.x - rect.left)),
        y: roundCoord(origin.y + (probeTranslate.y - rootTranslate.y - rect.top)),
        width,
        height,
      };
    },
    cleanup() {
      el.remove();
      if (activeProbe === el) activeProbe = null;
    },
  };
}
