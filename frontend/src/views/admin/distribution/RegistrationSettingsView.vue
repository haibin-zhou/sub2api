<template>
  <AppLayout>
    <div class="max-w-2xl">
      <div v-if="loading" class="flex justify-center py-12"><LoadingSpinner /></div>
      <div v-else-if="loadError" class="card p-6 text-center text-sm text-red-600 dark:text-red-400" data-testid="settings-error">
        {{ t('sales.loadFailed') }}
        <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="load">{{ t('sales.retry') }}</button>
      </div>
      <form v-else class="card space-y-6 p-5" novalidate @submit.prevent="save">
        <div v-for="key in TOGGLES" :key="key" class="flex items-start justify-between gap-4">
          <div class="min-w-0">
            <div class="text-sm font-medium text-gray-900 dark:text-white">{{ t(`sales.settings.${key}`) }}</div>
            <div class="text-xs text-gray-500 dark:text-gray-400">{{ t(`sales.settings.${key}Hint`) }}</div>
          </div>
          <Toggle
            :model-value="form[key]"
            class="flex-shrink-0"
            :aria-label="t(`sales.settings.${key}`)"
            :data-testid="`setting-${key}`"
            @update:model-value="form[key] = $event"
          />
        </div>
        <div>
          <label class="input-label" for="remind-minutes">{{ t('sales.settings.remindMinutes') }}</label>
          <input id="remind-minutes" v-model.number="form.remind_minutes" type="number" min="5" max="1440" step="1" class="input w-40" data-testid="setting-remind" />
        </div>
        <div>
          <label class="input-label" for="admin-emails">{{ t('sales.settings.adminEmails') }}</label>
          <textarea id="admin-emails" v-model="emails" rows="3" class="input" data-testid="setting-emails"></textarea>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('sales.settings.adminEmailsHint') }}</p>
        </div>
        <div>
          <label class="input-label" for="contact-wechat">{{ t('sales.settings.contactWechat') }}</label>
          <input id="contact-wechat" v-model="form.contact_wechat" type="text" maxlength="100" class="input" data-testid="setting-wechat" />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('sales.settings.contactHint') }}</p>
        </div>
        <div>
          <span class="input-label">{{ t('sales.settings.contactQr') }}</span>
          <QrUpload v-model="form.contact_wechat_qr" />
        </div>
        <p v-if="error" class="text-sm text-red-600 dark:text-red-400" data-testid="settings-invalid">{{ error }}</p>
        <button type="submit" class="btn btn-primary" :disabled="saving" data-testid="settings-save">{{ t('common.save') }}</button>
      </form>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { salesAdminAPI, type RegistrationSettings } from '@/api/admin/sales'
import { extractI18nErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Toggle from '@/components/common/Toggle.vue'
import QrUpload from '@/components/sales/QrUpload.vue'

const TOGGLES = ['review_enabled', 'invite_required', 'auto_approve'] as const

const { t } = useI18n()
const appStore = useAppStore()
const loading = ref(true)
const loadError = ref(false)
const saving = ref(false)
const error = ref('')
const emails = ref('')
const form = reactive<RegistrationSettings>({
  review_enabled: false,
  invite_required: false,
  auto_approve: false,
  remind_minutes: 30,
  admin_emails: [],
  contact_wechat: '',
  contact_wechat_qr: ''
})

function apply(settings: RegistrationSettings) {
  Object.assign(form, settings)
  emails.value = (settings.admin_emails || []).join('\n')
}

async function load() {
  loading.value = true
  try {
    apply(await salesAdminAPI.getSettings())
    loadError.value = false
  } catch {
    loadError.value = true
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value) return
  const list = emails.value.split(/[\s,;，；]+/).filter(Boolean)
  const minutes = Number(form.remind_minutes)
  error.value = ''
  if (list.some((e) => !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(e))) error.value = t('sales.settings.emailInvalid')
  else if (form.review_enabled && !list.length) error.value = t('sales.settings.emailRequired')
  else if (!Number.isInteger(minutes) || minutes < 5 || minutes > 1440) error.value = t('sales.settings.remindInvalid')
  if (error.value) return

  saving.value = true
  try {
    const saved = await salesAdminAPI.updateSettings({
      ...form,
      remind_minutes: minutes,
      admin_emails: list,
      contact_wechat: form.contact_wechat.trim()
    })
    if (saved) apply(saved)
    appStore.showSuccess(t('sales.saved'))
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'sales.errors', t('sales.saveFailed')))
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
