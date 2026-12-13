<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import * as echarts from 'echarts/core';
import { EffectScatterChart, MapChart } from 'echarts/charts';
import { GeoComponent, TooltipComponent, VisualMapComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { GeoCityPoint, GeoCountryPoint } from '@/queries/useAnalyticsQueries.js';
import { useI18n } from '@/i18n/index.js';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { getActivePinia } from 'pinia';
import { countryCodeToFlag, ensureWorldMapRegistered, getCountryDisplayName } from '@/utils/world-map.js';

echarts.use([MapChart, EffectScatterChart, GeoComponent, TooltipComponent, VisualMapComponent, CanvasRenderer]);

const props = defineProps<{
  countries: GeoCountryPoint[];
  cities: GeoCityPoint[];
}>();

const { t, locale } = useI18n();
const activePinia = getActivePinia();
const themeStore = activePinia ? useThemeStore() : null;
const isDark = computed(() => themeStore?.theme === 'dark');

const mapRef = ref<HTMLElement | null>(null);
let chartInstance: echarts.ECharts | null = null;
let resizeObserver: ResizeObserver | null = null;

const hasGeoData = computed(() => props.countries.length > 0 || props.cities.length > 0);

function renderMap(): void {
  if (!chartInstance) return;
  const dark = isDark.value;
  const areaBase = dark ? '#1e293b' : '#f1f5f9';
  const borderCol = dark ? '#334155' : '#cbd5e1';
  const hoverCol = dark ? '#334155' : '#e2e8f0';
  const tooltipBg = dark ? '#18181b' : '#ffffff';
  const tooltipBorder = dark ? '#27272a' : '#e4e4e7';
  const tooltipFg = dark ? '#f4f4f5' : '#18181b';

  const maxCountryVisits = Math.max(1, ...props.countries.map((c) => c.visits || 0));
  const countrySeriesData = props.countries.map((c) => ({
    name: c.code,
    value: c.visits,
    visitors: c.visitors,
    blocked: c.blocked,
    displayName: getCountryDisplayName(c.code, c.name, locale.value),
    flag: countryCodeToFlag(c.code),
  }));

  const maxCityVisits = Math.max(1, ...props.cities.map((c) => c.visits || 0));
  const citySeriesData = props.cities.map((c) => ({
    name: c.city,
    value: [c.lon, c.lat, c.visits],
    countryCode: c.countryCode,
    countryName: getCountryDisplayName(c.countryCode, c.country, locale.value),
    flag: countryCodeToFlag(c.countryCode),
    visitors: c.visitors,
  }));

  chartInstance.setOption(
    {
      tooltip: {
        trigger: 'item',
        backgroundColor: tooltipBg,
        borderColor: tooltipBorder,
        textStyle: { color: tooltipFg, fontSize: 12 },
        formatter: (params: unknown) => {
          const p = params as {
            seriesType?: string;
            name?: string;
            value?: unknown;
            data?: Record<string, unknown>;
          };
          if (p.seriesType === 'effectScatter' && p.data) {
            const d = p.data;
            const valArr = Array.isArray(p.value) ? p.value : [];
            const visits = Number(valArr[2] ?? 0);
            const flag = d.flag ? `${String(d.flag)} ` : '';
            return `<div style="font-weight:600">${flag}${String(p.name || '')} (${String(d.countryName || '')})</div>
              <div style="margin-top:4px">${t('analytics.mapCountryVisits')}: <b>${visits}</b></div>
              <div>${t('analytics.mapUniqueVisitors')}: <b>${Number(d.visitors || 0)}</b></div>`;
          }
          if (p.data && typeof p.data === 'object' && 'value' in p.data) {
            const d = p.data;
            const flag = d.flag ? `${String(d.flag)} ` : '';
            return `<div style="font-weight:600">${flag}${String(d.displayName || p.name || '')}</div>
              <div style="margin-top:4px">${t('analytics.mapCountryVisits')}: <b>${Number(d.value || 0)}</b></div>
              <div>${t('analytics.mapUniqueVisitors')}: <b>${Number(d.visitors || 0)}</b></div>
              <div>${t('analytics.mapBlockedVisits')}: <b>${Number(d.blocked || 0)}</b></div>`;
          }
          return '';
        },
      },
      visualMap: {
        min: 0,
        max: maxCountryVisits,
        show: props.countries.length > 0,
        left: 12,
        bottom: 12,
        itemWidth: 10,
        itemHeight: 70,
        textStyle: { color: dark ? '#a1a1aa' : '#64748b', fontSize: 10 },
        inRange: {
          color: dark ? ['#1e293b', '#0284c7', '#38bdf8'] : ['#e0f2fe', '#38bdf8', '#0369a1'],
        },
      },
      geo: {
        map: 'mihub-world',
        roam: true,
        zoom: 1.15,
        itemStyle: {
          areaColor: areaBase,
          borderColor: borderCol,
          borderWidth: 0.7,
        },
        emphasis: {
          label: { show: false },
          itemStyle: { areaColor: hoverCol },
        },
      },
      series: [
        {
          name: 'Countries',
          type: 'map',
          geoIndex: 0,
          data: countrySeriesData,
        },
        {
          name: 'Cities',
          type: 'effectScatter',
          coordinateSystem: 'geo',
          rippleEffect: { brushType: 'stroke', scale: 2.6 },
          symbolSize: (val: number[]) => {
            const v = Number(val?.[2] ?? 1);
            return 6 + Math.round((v / maxCityVisits) * 12);
          },
          itemStyle: {
            color: '#f59e0b',
            shadowBlur: 6,
            shadowColor: 'rgba(245, 158, 11, 0.5)',
          },
          data: citySeriesData,
        },
      ],
    },
    true,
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

watch([() => props.countries, () => props.cities, isDark, locale], () => {
  renderMap();
});

onUnmounted(() => {
  resizeObserver?.disconnect();
  resizeObserver = null;
  chartInstance?.dispose();
  chartInstance = null;
});
</script>

<template>
  <div class="relative h-[320px] sm:h-[360px] w-full rounded-md bg-inset/40 overflow-hidden">
    <div ref="mapRef" class="h-full w-full" data-testid="analytics-world-map" />
    <div
      v-if="!hasGeoData"
      class="pointer-events-none absolute inset-0 flex items-center justify-center bg-surface/40 backdrop-blur-[1px]"
    >
      <span class="rounded-md border border-line bg-surface/90 px-3 py-1.5 text-xs text-fg-subtle">
        {{ t('analytics.mapEmpty') }}
      </span>
    </div>
  </div>
</template>
