<script lang="ts" setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import * as echarts from 'echarts/core';
import { LineChart } from 'echarts/charts';
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { AnalyticsRange, AnalyticsTimeseriesPoint } from '@/queries/useAnalyticsQueries.js';
import { useI18n } from '@/i18n/index.js';
import { useThemeStore } from '@/stores/useThemeStore.js';
import { getActivePinia } from 'pinia';
import { readChartThemeTokens } from './chart-theme.js';

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer]);

const props = defineProps<{
  points: AnalyticsTimeseriesPoint[];
  range: AnalyticsRange;
  hiddenSeries?: {
    allowed?: boolean;
    blocked?: boolean;
    visitors?: boolean;
  };
}>();

const { t, locale } = useI18n();
const activePinia = getActivePinia();
const themeStore = activePinia ? useThemeStore() : null;
const isDark = computed(() => themeStore?.theme === 'dark');

const chartRef = ref<HTMLElement | null>(null);
let chartInstance: echarts.ECharts | null = null;
let resizeObserver: ResizeObserver | null = null;

function formatBucketTime(tsMs: number): string {
  const d = new Date(tsMs);
  if (props.range === '7d' || props.range === '30d') {
    return d.toLocaleDateString(locale.value, { month: '2-digit', day: '2-digit' });
  }
  return d.toLocaleTimeString(locale.value, { hour: '2-digit', minute: '2-digit', hour12: false });
}

function makeAreaGradient(topColor: string, bottomColor: string) {
  return {
    type: 'linear' as const,
    x: 0,
    y: 0,
    x2: 0,
    y2: 1,
    colorStops: [
      { offset: 0, color: topColor },
      { offset: 1, color: bottomColor },
    ],
  };
}

function renderChart(): void {
  if (!chartInstance) return;
  const {
    labelColor,
    splitColor,
    axisLineColor,
    pointerColor,
    tooltipBg,
    tooltipBorder,
    tooltipFg,
    tooltipExtraCssText,
  } = readChartThemeTokens(isDark.value);

  const hidden = props.hiddenSeries || {};
  const xLabels = props.points.map((pt) => formatBucketTime(pt.tsMs));
  const series = [
    !hidden.allowed && {
      id: 'allowed',
      name: t('analytics.trendAllowed'),
      type: 'line',
      smooth: 0.35,
      showSymbol: false,
      symbolSize: 5,
      lineStyle: { width: 2, color: '#10b981' },
      areaStyle: {
        color: makeAreaGradient('rgba(16, 185, 129, 0.22)', 'rgba(16, 185, 129, 0.01)'),
      },
      itemStyle: { color: '#10b981' },
      data: props.points.map((pt) => pt.allowedVisits),
    },
    !hidden.blocked && {
      id: 'blocked',
      name: t('analytics.trendBlocked'),
      type: 'line',
      smooth: 0.35,
      showSymbol: false,
      symbolSize: 5,
      lineStyle: { width: 2, color: '#f59e0b' },
      areaStyle: {
        color: makeAreaGradient('rgba(245, 158, 11, 0.18)', 'rgba(245, 158, 11, 0.01)'),
      },
      itemStyle: { color: '#f59e0b' },
      data: props.points.map((pt) => pt.blockedVisits),
    },
    !hidden.visitors && {
      id: 'visitors',
      name: t('analytics.trendVisitors'),
      type: 'line',
      smooth: 0.35,
      showSymbol: false,
      symbolSize: 5,
      lineStyle: { width: 1.5, type: 'dashed', color: '#38bdf8' },
      itemStyle: { color: '#38bdf8' },
      data: props.points.map((pt) => pt.uniqueVisitors),
    },
  ].filter(Boolean);

  chartInstance.setOption(
    {
      animationDuration: 300,
      animationDurationUpdate: 320,
      animationEasingUpdate: 'cubicOut',
      tooltip: {
        trigger: 'axis',
        backgroundColor: tooltipBg,
        borderColor: tooltipBorder,
        extraCssText: tooltipExtraCssText,
        textStyle: { color: tooltipFg, fontSize: 12 },
        axisPointer: {
          type: 'line',
          lineStyle: { color: pointerColor, type: 'dashed', width: 1 },
        },
      },
      legend: {
        show: false,
      },
      grid: {
        top: 12,
        left: 6,
        right: 12,
        bottom: 4,
        containLabel: true,
      },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: xLabels,
        axisLine: { lineStyle: { color: axisLineColor } },
        axisTick: { show: false },
        axisLabel: { color: labelColor, fontSize: 10 },
      },
      yAxis: {
        type: 'value',
        minInterval: 1,
        splitLine: { lineStyle: { color: splitColor, type: 'dashed' } },
        axisLabel: { color: labelColor, fontSize: 10 },
      },
      series,
    },
    { notMerge: false, replaceMerge: ['series'] },
  );
}

onMounted(() => {
  const el = chartRef.value;
  if (!el) return;
  try {
    chartInstance = echarts.init(el);
    renderChart();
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
    () => props.points,
    () => props.range,
    () => props.hiddenSeries,
    isDark,
    () => themeStore?.baseColor,
    () => themeStore?.accentColor,
    () => themeStore?.customColors,
    () => themeStore?.radiusScale,
    () => themeStore?.cornerShape,
    locale,
  ],
  () => {
    renderChart();
  },
  { deep: true },
);

onUnmounted(() => {
  resizeObserver?.disconnect();
  resizeObserver = null;
  chartInstance?.dispose();
  chartInstance = null;
});
</script>

<template>
  <div ref="chartRef" class="h-52 w-full" data-testid="analytics-trend-chart" />
</template>
