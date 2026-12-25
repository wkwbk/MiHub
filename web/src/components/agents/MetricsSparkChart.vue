<script lang="ts" setup>
import { computed, ref, useId } from 'vue';

export interface SparkChartSeries {
  id: string;
  label: string;
  color: string;
  values: Array<number | null>;
  fill?: boolean;
  strokeWidth?: number;
}

const props = withDefaults(
  defineProps<{
    series: SparkChartSeries[];
    timestamps: number[];
    height?: number;
    fixedMax?: number;
    minCeiling?: number;
    avgValue?: number | null;
    showGrid?: boolean;
    formatValue?: (val: number) => string;
    formatTime?: (ts: number) => string;
    formatMissing?: string;
  }>(),
  {
    height: 64,
    fixedMax: undefined,
    minCeiling: 1,
    avgValue: null,
    showGrid: false,
    formatValue: (val: number) => String(Math.round(val * 100) / 100),
    formatTime: undefined,
    formatMissing: '—',
  },
);

const uid = useId();
const hoverIndex = ref<number | null>(null);
const svgRef = ref<SVGSVGElement | null>(null);

const VIEW_W = 360;
const PAD_TOP = 6;
const PAD_BOTTOM = 4;

const viewH = computed(() => Math.max(40, props.height));
const plotH = computed(() => viewH.value - PAD_TOP - PAD_BOTTOM);

const pointCount = computed(() => {
  let maxLen = 0;
  for (const s of props.series) {
    if (s.values.length > maxLen) maxLen = s.values.length;
  }
  return maxLen;
});

const yMax = computed(() => {
  if (typeof props.fixedMax === 'number' && props.fixedMax > 0) {
    return props.fixedMax;
  }
  let peak = 0;
  for (const s of props.series) {
    for (const v of s.values) {
      if (typeof v === 'number' && Number.isFinite(v) && v > peak) peak = v;
    }
  }
  if (typeof props.avgValue === 'number' && props.avgValue > peak) {
    peak = props.avgValue;
  }
  const ceiling = Math.max(props.minCeiling, peak * 1.15);
  return ceiling > 0 ? ceiling : 1;
});

function xForIndex(i: number, total: number): number {
  if (total <= 1) return VIEW_W;
  return (i / (total - 1)) * VIEW_W;
}

function yForValue(v: number): number {
  const safe = Number.isFinite(v) && v > 0 ? v : 0;
  const ratio = Math.min(1, safe / yMax.value);
  return PAD_TOP + plotH.value * (1 - ratio);
}

/**
 * Builds smooth cubic Bézier path segments with monotonic-style tangent clamping
 * so curves stay clean, never overshoot, and break cleanly across null gaps.
 */
function buildSmoothPath(values: Array<number | null>): {
  line: string;
  area: string;
  points: Array<{ x: number; y: number } | null>;
} {
  const n = values.length;
  const bottomY = PAD_TOP + plotH.value;
  if (n === 0) {
    return { line: '', area: '', points: [] };
  }

  const pts: Array<{ x: number; y: number } | null> = values.map((v, i) => {
    if (typeof v !== 'number' || !Number.isFinite(v)) {
      return null;
    }
    return {
      x: xForIndex(i, n),
      y: yForValue(v),
    };
  });

  if (n === 1) {
    const only = pts[0];
    if (!only) {
      return { line: '', area: '', points: pts };
    }
    const line = `M 0 ${only.y.toFixed(2)} L ${VIEW_W} ${only.y.toFixed(2)}`;
    const area = `${line} L ${VIEW_W} ${bottomY.toFixed(2)} L 0 ${bottomY.toFixed(2)} Z`;
    return { line, area, points: [{ x: VIEW_W, y: only.y }] };
  }

  const lineParts: string[] = [];
  const areaParts: string[] = [];
  let seg: Array<{ x: number; y: number }> = [];

  const flushSeg = () => {
    if (seg.length === 0) return;
    if (seg.length === 1) {
      const p = seg[0];
      const x1 = Math.max(0, p.x - 1.5);
      const x2 = Math.min(VIEW_W, p.x + 1.5);
      lineParts.push(`M ${x1.toFixed(2)} ${p.y.toFixed(2)} L ${x2.toFixed(2)} ${p.y.toFixed(2)}`);
      seg = [];
      return;
    }

    const segParts: string[] = [`M ${seg[0].x.toFixed(2)} ${seg[0].y.toFixed(2)}`];
    for (let i = 0; i < seg.length - 1; i++) {
      const p0 = seg[Math.max(0, i - 1)];
      const p1 = seg[i];
      const p2 = seg[i + 1];
      const p3 = seg[Math.min(seg.length - 1, i + 2)];

      const dx = p2.x - p1.x;
      const cp1x = p1.x + dx / 3;
      const cp2x = p2.x - dx / 3;

      let cp1y = p1.y + (p2.y - p0.y) / 6;
      let cp2y = p2.y - (p3.y - p1.y) / 6;

      // Clamp control points between local segment bounds to avoid ringing/undershoot
      const minY = Math.min(p1.y, p2.y);
      const maxY = Math.max(p1.y, p2.y);
      cp1y = Math.max(minY, Math.min(maxY, cp1y));
      cp2y = Math.max(minY, Math.min(maxY, cp2y));

      segParts.push(
        `C ${cp1x.toFixed(2)} ${cp1y.toFixed(2)}, ${cp2x.toFixed(2)} ${cp2y.toFixed(2)}, ${p2.x.toFixed(2)} ${p2.y.toFixed(2)}`,
      );
    }

    const segLine = segParts.join(' ');
    lineParts.push(segLine);
    areaParts.push(
      `${segLine} L ${seg[seg.length - 1].x.toFixed(2)} ${bottomY.toFixed(2)} L ${seg[0].x.toFixed(2)} ${bottomY.toFixed(2)} Z`,
    );
    seg = [];
  };

  for (const pt of pts) {
    if (pt) {
      seg.push(pt);
    } else {
      flushSeg();
    }
  }
  flushSeg();

  return { line: lineParts.join(' '), area: areaParts.join(' '), points: pts };
}

const renderedSeries = computed(() =>
  props.series.map((s, idx) => ({
    ...s,
    gradId: `mihub-grad-${uid}-${idx}`,
    strokeWidth: s.strokeWidth ?? 1.75,
    ...buildSmoothPath(s.values),
  })),
);

const avgLineY = computed(() => {
  if (props.avgValue === null || props.avgValue === undefined || !Number.isFinite(props.avgValue)) {
    return null;
  }
  return yForValue(props.avgValue);
});

const gridLinesY = computed(() => {
  if (!props.showGrid) return [];
  return [0.25, 0.5, 0.75].map((ratio) => PAD_TOP + plotH.value * ratio);
});

function handlePointerMove(e: PointerEvent) {
  const n = pointCount.value;
  if (n <= 1 || !svgRef.value) {
    hoverIndex.value = null;
    return;
  }
  const rect = svgRef.value.getBoundingClientRect();
  if (rect.width <= 0) return;
  const rel = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
  hoverIndex.value = Math.round(rel * (n - 1));
}

function handlePointerLeave() {
  hoverIndex.value = null;
}

const hoverX = computed(() => {
  if (hoverIndex.value === null || pointCount.value <= 1) return null;
  return xForIndex(hoverIndex.value, pointCount.value);
});

const hoverPercentX = computed(() => {
  if (hoverIndex.value === null || pointCount.value <= 1) return 50;
  return (hoverIndex.value / (pointCount.value - 1)) * 100;
});

const hoverTimeLabel = computed(() => {
  if (hoverIndex.value === null) return '';
  const ts = props.timestamps[hoverIndex.value];
  if (!ts) return '';
  if (props.formatTime) return props.formatTime(ts);
  const d = new Date(ts);
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  const ss = String(d.getSeconds()).padStart(2, '0');
  return `${hh}:${mm}:${ss}`;
});

const hoverItems = computed(() => {
  if (hoverIndex.value === null) return [];
  const idx = hoverIndex.value;
  return props.series.map((s) => {
    const raw = s.values[idx];
    const hasVal = typeof raw === 'number' && Number.isFinite(raw);
    return {
      id: s.id,
      label: s.label,
      color: s.color,
      valueText: hasVal ? props.formatValue(raw) : props.formatMissing,
    };
  });
});

// Tall charts (netdiag, speed, sockets) sit inside overflow-hidden containers,
// so keep their tooltip inside the plot area beside the crosshair; compact mini-sparklines float above.
const isInlineTooltip = computed(() => props.height >= 96);

const tooltipStyle = computed(() => {
  if (isInlineTooltip.value) {
    if (hoverPercentX.value <= 62) {
      return {
        top: '6px',
        left: `calc(${hoverPercentX.value}% + 10px)`,
        transform: 'none',
      };
    }
    return {
      top: '6px',
      left: `calc(${hoverPercentX.value}% - 10px)`,
      transform: 'translateX(-100%)',
    };
  }
  return {
    top: '-4px',
    left: `${Math.min(82, Math.max(18, hoverPercentX.value))}%`,
    transform: 'translate(-50%, -100%)',
  };
});
</script>

<template>
  <div
    :style="{ height: `${height}px` }"
    class="relative w-full select-none"
    @pointerleave="handlePointerLeave"
    @pointermove="handlePointerMove"
  >
    <svg
      ref="svgRef"
      :viewBox="`0 0 ${VIEW_W} ${viewH}`"
      class="w-full h-full overflow-visible block"
      preserveAspectRatio="none"
    >
      <defs>
        <linearGradient v-for="s in renderedSeries" :id="s.gradId" :key="s.gradId" x1="0" x2="0" y1="0" y2="1">
          <stop :stop-color="s.color" offset="0%" stop-opacity="0.24" />
          <stop :stop-color="s.color" offset="100%" stop-opacity="0.01" />
        </linearGradient>
      </defs>

      <!-- Subtle horizontal gridlines -->
      <line
        v-for="(gy, gIdx) in gridLinesY"
        :key="gIdx"
        :x2="VIEW_W"
        :y1="gy"
        :y2="gy"
        stroke="var(--line)"
        stroke-dasharray="2 3"
        stroke-width="1"
        vector-effect="non-scaling-stroke"
        x1="0"
      />

      <!-- Baseline -->
      <line
        :x2="VIEW_W"
        :y1="PAD_TOP + plotH"
        :y2="PAD_TOP + plotH"
        stroke="var(--line-subtle)"
        stroke-width="1"
        vector-effect="non-scaling-stroke"
        x1="0"
      />

      <!-- Dashed average line -->
      <line
        v-if="avgLineY !== null && pointCount > 0"
        :stroke="series[0]?.color || 'var(--fg-subtle)'"
        :x2="VIEW_W"
        :y1="avgLineY"
        :y2="avgLineY"
        stroke-dasharray="3 3"
        stroke-opacity="0.45"
        stroke-width="1"
        vector-effect="non-scaling-stroke"
        x1="0"
      />

      <!-- Area fills -->
      <template v-for="s in renderedSeries" :key="`area-${s.id}`">
        <path v-if="s.fill !== false && s.area" :d="s.area" :fill="`url(#${s.gradId})`" />
      </template>

      <!-- Lines -->
      <template v-for="s in renderedSeries" :key="`line-${s.id}`">
        <path
          v-if="s.line"
          :d="s.line"
          :stroke="s.color"
          :stroke-width="s.strokeWidth"
          fill="none"
          stroke-linecap="round"
          stroke-linejoin="round"
          vector-effect="non-scaling-stroke"
        />
      </template>

      <!-- Hover crosshair -->
      <line
        v-if="hoverX !== null"
        :x1="hoverX"
        :x2="hoverX"
        :y1="PAD_TOP"
        :y2="PAD_TOP + plotH"
        stroke="var(--line-strong)"
        stroke-dasharray="2 2"
        stroke-width="1"
        vector-effect="non-scaling-stroke"
      />
    </svg>

    <!-- Hover dots rendered in HTML overlay so they stay circular regardless of aspect ratio -->
    <template v-if="hoverIndex !== null && pointCount > 1">
      <template v-for="s in renderedSeries" :key="`dot-${s.id}`">
        <span
          v-if="s.points[hoverIndex]"
          :style="{
            left: `${hoverPercentX}%`,
            top: `${((s.points[hoverIndex]?.y ?? viewH) / viewH) * 100}%`,
            backgroundColor: s.color,
          }"
          class="pointer-events-none absolute h-2 w-2 rounded-full -translate-x-1/2 -translate-y-1/2 ring-2 ring-surface"
        />
      </template>

      <!-- Crisp floating tooltip -->
      <div
        :style="tooltipStyle"
        class="pointer-events-none absolute z-20 rounded-md border border-line-strong bg-popover px-2 py-1 text-[10px] font-mono text-fg shadow-md whitespace-nowrap"
        data-testid="spark-chart-tooltip"
      >
        <div v-if="hoverTimeLabel" class="text-fg-subtle mb-0.5">{{ hoverTimeLabel }}</div>
        <div v-for="item in hoverItems" :key="item.id" class="flex items-center gap-1.5 tabular-nums">
          <span :style="{ backgroundColor: item.color }" class="h-1.5 w-1.5 rounded-full shrink-0" />
          <span class="text-fg-muted">{{ item.label }}</span>
          <span class="font-semibold text-fg ml-auto">{{ item.valueText }}</span>
        </div>
      </div>
    </template>
  </div>
</template>
