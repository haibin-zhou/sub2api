<template>
  <div class="space-y-2">
    <img
      v-if="isSafeQrDataUrl(modelValue)"
      :src="modelValue"
      :alt="t('sales.qr.alt')"
      class="h-40 w-40 rounded-lg border border-gray-200 bg-white object-contain p-1 dark:border-dark-600"
      data-testid="qr-preview"
    />
    <div class="flex flex-wrap items-center gap-2">
      <label class="btn btn-secondary cursor-pointer text-sm">
        {{ modelValue ? t('sales.qr.replace') : t('sales.qr.upload') }}
        <input type="file" accept="image/png,image/jpeg,image/webp" class="hidden" data-testid="qr-input" @change="onChange" />
      </label>
      <button v-if="modelValue" type="button" class="btn btn-secondary text-sm" data-testid="qr-remove" @click="emit('update:modelValue', '')">
        {{ t('sales.qr.remove') }}
      </button>
    </div>
    <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('sales.qr.hint') }}</p>
    <p v-if="error" class="text-xs text-red-600 dark:text-red-400" data-testid="qr-error">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { compressQrImage, isSafeQrDataUrl, QR_ACCEPT_TYPES, QR_MAX_INPUT_BYTES } from '@/utils/wechatQr'

defineProps<{ modelValue: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const { t } = useI18n()
const error = ref('')

async function onChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  error.value = ''
  if (!QR_ACCEPT_TYPES.includes(file.type)) {
    error.value = t('sales.qr.typeError')
    return
  }
  if (file.size > QR_MAX_INPUT_BYTES) {
    error.value = t('sales.qr.sizeError')
    return
  }
  try {
    const url = await compressQrImage(file)
    if (!url) error.value = t('sales.qr.sizeError')
    else emit('update:modelValue', url)
  } catch {
    error.value = t('sales.qr.readError')
  }
}
</script>
