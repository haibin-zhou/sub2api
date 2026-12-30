<template>
  <AppLayout>
    <ReviewList
      :key="keyword"
      :adapter="adminReviewAdapter"
      :initial-keyword="keyword"
      admin
      @changed="badge.loadAdmin()"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import ReviewList from '@/components/sales/ReviewList.vue'
import { adminReviewAdapter } from '@/components/sales/adapters'
import { useSalesBadgeStore } from '@/stores/salesBadge'

const route = useRoute()
const badge = useSalesBadgeStore()
// 从用户列表的「去审核」带邮箱过来
const keyword = computed(() => (typeof route.query.keyword === 'string' ? route.query.keyword : ''))
</script>
