<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { Minus, Plus, RotateCcw } from '@lucide/vue';
import * as echarts from 'echarts/core';
import { MapChart, ScatterChart } from 'echarts/charts';
import { GeoComponent, TooltipComponent, VisualMapComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { GeoCityPoint, GeoCountryPoint } from '@/queries/useAnalyticsQueries.js';
import { useI18n } from '@/i18n/index.js';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { getActivePinia } from 'pinia';
import { getCountryDisplayName } from '@/utils/country-flag.js';
import { ensureWorldMapRegistered } from '@/utils/world-map.js';
import { readChartThemeTokens } from './chart-theme.js';

echarts.use([MapChart, ScatterChart, GeoComponent, TooltipComponent, VisualMapComponent, CanvasRenderer]);

const props = defineProps<{
  countries: GeoCountryPoint[];
  cities: GeoCityPoint[];
}>();

const { t, locale } = useI18n();
const activePinia = getActivePinia();
const themeStore = activePinia ? useThemeStore() : null;
const isDark = computed(() => themeStore?.theme === 'dark');

const INITIAL_ZOOM = 1.18;
const INITIAL_CENTER: [number, number] = [12, 16];
const MIN_ZOOM = 1;
const MAX_ZOOM = 8;

const mapRef = ref<HTMLElement | null>(null);
const currentZoom = ref(INITIAL_ZOOM);
let chartInstance: echarts.ECharts | null = null;
let resizeObserver: ResizeObserver | null = null;
let geoInitialized = false;

const hasGeoData = computed(() => props.countries.length > 0 || props.cities.length > 0);

function applyMapZoom(nextZoom: number, resetCenter = false): void {
  const clamped = Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, Number(nextZoom.toFixed(2))));
  currentZoom.value = clamped;
  chartInstance?.setOption({
    geo: {
      zoom: clamped,
      ...(resetCenter ? { center: INITIAL_CENTER } : {}),
    },
  });
}

function zoomIn(): void {
  applyMapZoom(currentZoom.value * 1.45);
}

function zoomOut(): void {
  applyMapZoom(currentZoom.value / 1.45);
}

function resetView(): void {
  applyMapZoom(INITIAL_ZOOM, true);
}

function renderMap(): void {
  if (!chartInstance) return;
  const dark = isDark.value;
  const {
    areaBase,
    areaBorder: borderCol,
    areaHover: hoverCol,
    labelColor,
    tooltipBg,
    tooltipBorder,
    tooltipFg,
    tooltipExtraCssText,
  } = readChartThemeTokens(dark);

  const maxCountryVisits = Math.max(1, ...props.countries.map((c) => c.visits || 0));
  const countrySeriesData = props.countries.map((c) => ({
    name: c.code,
    value: c.visits,
    visitors: c.visitors,
    blocked: c.blocked,
    displayName: getCountryDisplayName(c.code, c.name, locale.value),
  }));

  const maxCityVisits = Math.max(1, ...props.cities.map((c) => c.visits || 0));
  const citySeriesData = props.cities.map((c) => ({
    name: c.city,
    value: [c.lon, c.lat, c.visits],
    countryCode: c.countryCode,
    countryName: getCountryDisplayName(c.countryCode, c.country, locale.value),
    visitors: c.visitors,
  }));

  const geoOption: Record<string, unknown> = {
    map: 'mihub-world',
    roam: 'move',
    scaleLimit: { min: MIN_ZOOM, max: MAX_ZOOM },
    itemStyle: {
      areaColor: areaBase,
      borderColor: borderCol,
      borderWidth: 0.7,
    },
    emphasis: {
      label: { show: false },
      itemStyle: { areaColor: hoverCol },
    },
  };
  if (!geoInitialized) {
    geoOption.zoom = INITIAL_ZOOM;
    geoOption.center = INITIAL_CENTER;
    currentZoom.value = INITIAL_ZOOM;
    geoInitialized = true;
  }

  chartInstance.setOption(
    {
      animationDuration: 300,
      animationDurationUpdate: 300,
      animationEasingUpdate: 'cubicOut',
      tooltip: {
        trigger: 'item',
        backgroundColor: tooltipBg,
        borderColor: tooltipBorder,
        extraCssText: tooltipExtraCssText,
        textStyle: { color: tooltipFg, fontSize: 12 },
        formatter: (params: unknown) => {
          const p = params as {
            seriesType?: string;
            name?: string;
            value?: unknown;
            data?: Record<string, unknown>;
          };
          if (p.seriesType === 'scatter' && p.data) {
            const d = p.data;
            const valArr = Array.isArray(p.value) ? p.value : [];
            const visits = Number(valArr[2] ?? 0);
            const countryLabel = String(d.countryName || '');
            return `<div style="font-weight:600;margin-bottom:4px">${String(p.name || '')}${countryLabel ? ` · ${countryLabel}` : ''}</div>
              <div style="display:flex;justify-content:space-between;gap:14px"><span>${t('analytics.mapCountryVisits')}</span><b>${visits}</b></div>
              <div style="display:flex;justify-content:space-between;gap:14px"><span>${t('analytics.mapUniqueVisitors')}</span><b>${Number(d.visitors || 0)}</b></div>`;
          }
          if (p.data && typeof p.data === 'object' && 'value' in p.data) {
            const d = p.data;
            return `<div style="font-weight:600;margin-bottom:4px">${String(d.displayName || p.name || '')}</div>
              <div style="display:flex;justify-content:space-between;gap:14px"><span>${t('analytics.mapCountryVisits')}</span><b>${Number(d.value || 0)}</b></div>
              <div style="display:flex;justify-content:space-between;gap:14px"><span>${t('analytics.mapUniqueVisitors')}</span><b>${Number(d.visitors || 0)}</b></div>
              <div style="display:flex;justify-content:space-between;gap:14px"><span>${t('analytics.mapBlockedVisits')}</span><b>${Number(d.blocked || 0)}</b></div>`;
          }
          return '';
        },
      },
      visualMap: {
        seriesIndex: 0,
        min: 0,
        max: maxCountryVisits,
        show: props.countries.length > 0,
        left: 12,
        bottom: 12,
        itemWidth: 10,
        itemHeight: 64,
        textStyle: { color: labelColor, fontSize: 10 },
        inRange: {
          color: dark ? ['#1e293b', '#0284c7', '#38bdf8'] : ['#e0f2fe', '#38bdf8', '#0369a1'],
        },
      },
      geo: geoOption,
      series: [
        {
          id: 'countries',
          name: 'Countries',
          type: 'map',
          geoIndex: 0,
          data: countrySeriesData,
        },
        {
          id: 'cities',
          name: 'Cities',
          type: 'scatter',
          coordinateSystem: 'geo',
          symbolSize: (val: number[]) => {
            const v = Number(val?.[2] ?? 1);
            return 7 + Math.round((v / maxCityVisits) * 11);
          },
          itemStyle: {
            color: dark ? '#fbbf24' : '#f97316',
            borderColor: dark ? '#0f172a' : '#ffffff',
            borderWidth: 2,
            opacity: dark ? 0.95 : 0.92,
          },
          emphasis: {
            scale: 1.35,
            itemStyle: {
              opacity: 1,
            },
          },
          data: citySeriesData,
        },
      ],
    },
    { notMerge: false },
  );
}

onMounted(() => {
  const el = mapRef.value;
  if (!el) return;
  try {
    ensureWorldMapRegistered(echarts);
    chartInstance = echarts.init(el);
    renderMap();
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => {
        chartInstance?.resize();
      });
      resizeObserver.observe(el);
    }
  } catch {
    // Guard against headless test environments without Canvas 2D
  }
});

watch(
  [
    () => props.countries,
    () => props.cities,
    isDark,
    () => themeStore?.accentColor,
    () => themeStore?.customColors,
    () => themeStore?.radiusScale,
    () => themeStore?.cornerShape,
    () => themeStore?.cornerShapeScope,
    locale,
  ],
  () => {
    renderMap();
  },
  { deep: true },
);

onUnmounted(() => {
  resizeObserver?.disconnect();
  resizeObserver = null;
  chartInstance?.dispose();
  chartInstance = null;
  geoInitialized = false;
});
</script>

<template>
  <div
    class="relative flex-1 min-h-[340px] sm:min-h-[380px] w-full rounded-md border border-line-subtle bg-canvas/50 dark:bg-inset/60 overflow-hidden"
  >
    <div ref="mapRef" class="h-full w-full" data-testid="analytics-world-map" />

    <div
      class="absolute right-3 bottom-3 z-10 inline-flex flex-col rounded-md border border-line bg-surface/95 backdrop-blur-xs shadow-sm overflow-hidden"
    >
      <button
        :aria-label="t('analytics.mapZoomIn')"
        :disabled="currentZoom >= MAX_ZOOM"
        :title="t('analytics.mapZoomIn')"
        class="inline-flex h-7 w-7 rounded-none items-center justify-center text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
        data-testid="map-zoom-in"
        type="button"
        @click="zoomIn"
      >
        <Plus class="h-3.5 w-3.5" stroke-width="1.75" />
      </button>
      <button
        :aria-label="t('analytics.mapZoomOut')"
        :disabled="currentZoom <= MIN_ZOOM"
        :title="t('analytics.mapZoomOut')"
        class="inline-flex h-7 w-7 rounded-none border-t border-line items-center justify-center text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed"
        data-testid="map-zoom-out"
        type="button"
        @click="zoomOut"
      >
        <Minus class="h-3.5 w-3.5" stroke-width="1.75" />
      </button>
      <button
        :aria-label="t('analytics.mapResetView')"
        :title="t('analytics.mapResetView')"
        class="inline-flex h-7 w-7 rounded-none border-t border-line items-center justify-center text-fg-muted hover:bg-hover hover:text-fg transition-colors cursor-pointer"
        data-testid="map-reset-view"
        type="button"
        @click="resetView"
      >
        <RotateCcw class="h-3.5 w-3.5" stroke-width="1.75" />
      </button>
    </div>

    <div
      v-if="!hasGeoData"
      class="pointer-events-none absolute inset-0 flex items-center justify-center bg-surface/40 backdrop-blur-[1px]"
    >
      <span class="rounded-md border border-line bg-surface/95 shadow-xs px-3 py-1.5 text-xs text-fg-muted">
        {{ t('analytics.mapEmpty') }}
      </span>
    </div>
  </div>
</template>
