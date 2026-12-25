<script lang="ts" setup>
import { Skeleton } from '@/components/ui/skeleton/index.js';
</script>

<template>
  <div class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-10 md:py-14" data-testid="public-profiles-skeleton">
    <div class="space-y-6">
      <Skeleton class="h-9 w-36" />
      <div class="space-y-3">
        <Skeleton class="h-10 w-full max-w-3xl" />
        <Skeleton class="h-10 w-full max-w-2xl bg-active/70" />
        <Skeleton class="h-4 w-full max-w-4xl bg-active/60" />
        <Skeleton class="h-4 w-full max-w-3xl bg-active/50" />
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-6 pt-4">
        <div v-for="i in 6" :key="i" class="bezel-card">
          <Skeleton class="h-60 bezel-card-inner rounded-lg" />
        </div>
      </div>
    </div>
  </div>
</template>
