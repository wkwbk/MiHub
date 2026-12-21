<script lang="ts" setup>
import { Skeleton } from '@/components/ui/skeleton/index.js';
</script>

<template>
  <div class="space-y-6">
    <!-- 标题区域 -->
    <div class="flex justify-between items-center">
      <Skeleton class="h-7 w-48 animate-none" />
      <div class="flex gap-2">
        <Skeleton class="h-8 w-24 rounded-md animate-none" />
        <Skeleton class="h-8 w-20 rounded-md animate-none" />
      </div>
    </div>

    <!-- 统计卡片 -->
    <div class="grid grid-cols-2 md:grid-cols-4 gap-3 sm:gap-4">
      <div v-for="i in 4" :key="i" class="bezel-card animate-pulse">
        <div class="bezel-card-inner p-3.5 sm:p-4">
          <Skeleton class="h-3 w-1/2 mb-3" />
          <Skeleton class="h-7 w-3/4" />
        </div>
        <div class="bezel-card-tray">
          <Skeleton class="h-2.5 w-2/3" />
        </div>
      </div>
    </div>

    <!-- 内容区域 -->
    <div class="space-y-3">
      <div v-for="i in 4" :key="i" class="bezel-card">
        <Skeleton class="h-14 bezel-card-inner rounded-[var(--mihub-radius-card-inner)]" />
      </div>
    </div>
  </div>
</template>
