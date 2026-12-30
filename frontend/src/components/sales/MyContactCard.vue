<template>
  <div class="card p-5" data-testid="my-contact">
    <div class="font-medium">{{ t('sales.contact.title') }}</div>
    <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('sales.contact.hint') }}</p>
    <div v-if="loading" class="flex justify-center py-6"><LoadingSpinner /></div>
    <div v-else-if="loadError" class="mt-3 text-sm text-red-600 dark:text-red-400">
      {{ t('sales.loadFailed') }}
      <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="load">{{ t('sales.retry') }}</button>
    </div>
    <form v-else class="mt-4 max-w-md space-y-4" @submit.prevent="save">
      <div>
        <label class="input-label" for="my-wechat">{{ t('sales.wechat') }}</label>
        <input id="my-wechat" v-model="wechat" type="text" maxlength="100" class="input" data-testid="contact-wechat" />
      </div>
      <div>
        <span class="input-label">{{ t('sales.qr.label') }}</span>
        <QrUpload v-model="qr" />
      </div>
      <button type="submit" class="btn btn-primary" :disabled="saving" data-testid="contact-save">{{ t('common.save') }}</button>
    </form>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { salesAPI } from '@/api/sales'
import { extractI18nErrorMessage } from '@/utils/apiError'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import QrUpload from './QrUpload.vue'

const { t } = useI18n()
const appStore = useAppStore()
const wechat = ref('')
const qr = ref('')
const loading = ref(true)
const loadError = ref(false)
const saving = ref(false)

async function load() {
  loading.value = true
  try {
    const res = await salesAPI.getContact()
    wechat.value = res?.wechat || ''
    qr.value = res?.wechat_qr || ''
    loadError.value = false
  } catch {
    // 加载失败时不给编辑，避免空值覆盖已有资料
    loadError.value = true
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value) return
  saving.value = true
  try {
    await salesAPI.updateContact({ wechat: wechat.value.trim(), wechat_qr: qr.value })
    appStore.showSuccess(t('sales.saved'))
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'sales.errors', t('sales.saveFailed')))
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
