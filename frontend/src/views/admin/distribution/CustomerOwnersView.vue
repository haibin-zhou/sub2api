<template>
  <AppLayout>
    <CustomerList :adapter="adminCustomerAdapter" admin />
  </AppLayout>
</template>

<script setup lang="ts">
import AppLayout from '@/components/layout/AppLayout.vue'
import CustomerList from '@/components/sales/CustomerList.vue'
import { adminCustomerAdapter } from '@/components/sales/adapters'
</script>
