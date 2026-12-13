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

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer]);

const props = defineProps<{
  points: AnalyticsTimeseriesPoint[];
  range: AnalyticsRange;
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

function renderChart(): void {
  if (!chartInstance) return;
  const dark = isDark.value;
  const labelColor = dark ? '#a1a1aa' : '#71717a';
  const splitColor = dark ? 'rgba(255,255,255,0.06)' : 'rgba(0,0,0,0.06)';
  const tooltipBg = dark ? '#18181b' : '#ffffff';
  const tooltipBorder = dark ? '#27272a' : '#e4e4e7';
  const tooltipFg = dark ? '#f4f4f5' : '#18181b';

  const xLabels = props.points.map((pt) => formatBucketTime(pt.tsMs));
  chartInstance.setOption(
    {
      tooltip: {
        trigger: 'axis',
        backgroundColor: tooltipBg,
        borderColor: tooltipBorder,
        textStyle: { color: tooltipFg, fontSize: 12 },
      },
      legend: {
        top: 0,
        right: 0,
        itemWidth: 10,
        itemHeight: 6,
        textStyle: { color: labelColor, fontSize: 11 },
      },
      grid: {
        top: 30,
        left: 8,
        right: 10,
        bottom: 4,
        containLabel: true,
      },
      xAxis: {
        type: 'category',
        boundaryGap: false,
        data: xLabels,
        axisLine: { lineStyle: { color: splitColor } },
        axisLabel: { color: labelColor, fontSize: 10 },
      },
      yAxis: {
        type: 'value',
        minInterval: 1,
        splitLine: { lineStyle: { color: splitColor } },
        axisLabel: { color: labelColor, fontSize: 10 },
      },
      series: [
        {
          name: t('analytics.trendAllowed'),
          type: 'line',
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: '#10b981' },
          areaStyle: { color: 'rgba(16, 185, 129, 0.14)' },
          itemStyle: { color: '#10b981' },
          data: props.points.map((pt) => pt.allowedVisits),
        },
        {
          name: t('analytics.trendBlocked'),
          type: 'line',
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 2, color: '#f59e0b' },
          areaStyle: { color: 'rgba(245, 158, 11, 0.12)' },
          itemStyle: { color: '#f59e0b' },
          data: props.points.map((pt) => pt.blockedVisits),
        },
        {
          name: t('analytics.trendVisitors'),
          type: 'line',
          smooth: true,
          showSymbol: false,
          lineStyle: { width: 1.5, type: 'dashed', color: '#38bdf8' },
          itemStyle: { color: '#38bdf8' },
          data: props.points.map((pt) => pt.uniqueVisitors),
        },
      ],
    },
    true,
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

watch([() => props.points, () => props.range, isDark, locale], () => {
  renderChart();
});

onUnmounted(() => {
  resizeObserver?.disconnect();
  resizeObserver = null;
  chartInstance?.dispose();
  chartInstance = null;
});
</script>

<template>
  <div ref="chartRef" class="h-56 w-full" data-testid="analytics-trend-chart" />
</template>
