<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <input
          v-model="search"
          type="text"
          class="input w-64"
          :placeholder="t('admin.distribution.distributors.searchPlaceholder')"
          data-testid="search-input"
          @keyup.enter="reload(true)"
        />
        <div class="flex gap-2">
          <button class="btn btn-secondary" :disabled="loading" :title="t('common.refresh')" @click="reload()">
            <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
          </button>
          <button class="btn btn-primary" data-testid="certify-btn" @click="openCertify">
            {{ t('admin.distribution.distributors.certify') }}
          </button>
        </div>
      </div>

      <div class="card overflow-hidden">
        <div v-if="loading && !items.length" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
        <div v-else-if="!items.length" class="py-12 text-center text-sm text-gray-500 dark:text-gray-400" data-testid="distributors-empty">
          {{ t('admin.distribution.distributors.empty') }}
        </div>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead class="whitespace-nowrap bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">
              <tr>
                <th class="px-3 py-3 font-medium">{{ t('admin.distribution.distributors.columns.email') }}</th>
                <th class="px-3 py-3 font-medium">{{ t('admin.distribution.distributors.columns.level') }}</th>
                <th class="px-3 py-3 font-medium">{{ t('admin.distribution.distributors.columns.status') }}</th>
                <th class="px-3 py-3 font-medium">{{ t('admin.distribution.distributors.columns.amounts') }}</th>
                <th class="px-3 py-3 font-medium">{{ t('admin.distribution.distributors.columns.affCode') }}</th>
                <th class="px-3 py-3 text-right font-medium">{{ t('admin.distribution.distributors.columns.invitees') }}</th>
                <th class="px-3 py-3 text-right font-medium">{{ t('admin.distribution.distributors.columns.pending') }}</th>
                <th class="px-3 py-3 text-right font-medium">{{ t('admin.distribution.distributors.columns.unpaid') }}</th>
                <th class="px-3 py-3 text-right font-medium">{{ t('admin.distribution.distributors.columns.paid') }}</th>
                <th class="px-3 py-3 font-medium">{{ t('admin.distribution.distributors.columns.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="d in items" :key="d.user_id" class="text-gray-700 dark:text-gray-300" data-testid="distributor-row">
                <td class="px-3 py-3">
                  <div>{{ d.email }}</div>
                  <div class="text-xs text-gray-500 dark:text-gray-400">
                    {{ d.display_name || d.username || '-' }} · {{ t(`admin.distribution.kind.${d.kind}`) }}
                  </div>
                </td>
                <td class="px-3 py-3 whitespace-nowrap" data-testid="level-cell">
                  <template v-if="d.level === 2">
                    <div>{{ t('admin.distribution.distributors.level2') }}</div>
                    <div class="text-xs text-gray-500 dark:text-gray-400">
                      {{ t('admin.distribution.distributors.parent', { name: d.parent_display_name || d.parent_email }) }}
                    </div>
                  </template>
                  <template v-else>
                    <div>{{ t('admin.distribution.distributors.level1') }}</div>
                    <div v-if="d.child_count > 0" class="text-xs text-gray-500 dark:text-gray-400" data-testid="child-count">
                      {{ t('admin.distribution.distributors.childCount', { count: d.child_count }) }}
                    </div>
                  </template>
                </td>
                <td class="px-3 py-3 whitespace-nowrap">
                  <div class="flex items-center gap-2">
                    <Toggle
                      :model-value="d.status === 'active'"
                      class="disabled:cursor-not-allowed disabled:opacity-50"
                      :disabled="busy.has(d.user_id)"
                      :aria-label="t('admin.distribution.distributors.toggleLabel', { email: d.email })"
                      data-testid="toggle-status"
                      @update:model-value="onToggle(d, $event)"
                    />
                    <span :class="d.status === 'active' ? 'text-green-600 dark:text-green-400' : 'text-amber-600 dark:text-amber-400'">
                      {{ t(`admin.distribution.status.${d.status}`) }}
                    </span>
                  </div>
                </td>
                <td class="px-3 py-3 whitespace-nowrap">
                  <div>
                    {{ t('admin.distribution.tier.low') }} {{ usd(d.effective_low_usd) }}
                    <span v-if="d.low_amount_usd == null" class="text-xs text-gray-400" data-testid="low-default">({{ t('admin.distribution.default') }})</span>
                  </div>
                  <div>
                    {{ t('admin.distribution.tier.high') }} {{ usd(d.effective_high_usd) }}
                    <span v-if="d.high_amount_usd == null" class="text-xs text-gray-400" data-testid="high-default">({{ t('admin.distribution.default') }})</span>
                  </div>
                  <div v-if="d.effective_renewal" class="text-xs text-gray-500 dark:text-gray-400" data-testid="renewal-line">
                    {{ formatRenewal(t, d.effective_renewal, true) }}
                    <span v-if="d.level !== 2 && !d.renewal" class="text-gray-400" data-testid="renewal-default">({{ t('admin.distribution.default') }})</span>
                  </div>
                </td>
                <td class="px-3 py-3 whitespace-nowrap">
                  <div class="font-mono">{{ d.aff_code }}</div>
                  <button class="btn btn-secondary mt-1 px-2 py-1 text-xs" data-testid="copy-link" @click="copyLink(d)">
                    {{ t('admin.distribution.distributors.copyLink') }}
                  </button>
                </td>
                <td class="px-3 py-3 text-right whitespace-nowrap">{{ d.invitee_count }} / {{ d.converted_count }}</td>
                <td class="px-3 py-3 text-right">{{ usd(d.pending_usd) }}</td>
                <td class="px-3 py-3 text-right">{{ usd(d.unpaid_usd) }}</td>
                <td class="px-3 py-3 text-right">{{ usd(d.paid_usd) }}</td>
                <td class="px-3 py-3 whitespace-nowrap">
                  <button class="btn btn-secondary mr-1 px-2 py-1 text-xs" data-testid="edit-btn" @click="openEdit(d)">{{ t('common.edit') }}</button>
                  <button class="btn btn-secondary px-2 py-1 text-xs" data-testid="bind-btn" @click="openBind(d)">{{ t('admin.distribution.distributors.bindInvitee') }}</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="onPage"
          @update:pageSize="onPageSize"
        />
      </div>
    </div>

    <DistributorFormDialog :show="formShow" :mode="formMode" :distributor="current" @close="formShow = false" @saved="onSaved" />
    <BindInviteeDialog :show="bindShow" :distributor="current" @close="bindShow = false" @saved="onBound" />
    <ConfirmDialog
      :show="!!confirmTarget"
      :title="t('admin.distribution.distributors.disableTitle')"
      :message="disableMessage"
      danger
      @confirm="confirmDisable"
      @cancel="confirmTarget = null"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { distributorsAdminAPI, type DistributorStatus, type DistributorView } from '@/api/admin/distributors'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import DistributorFormDialog from './components/DistributorFormDialog.vue'
import BindInviteeDialog from './components/BindInviteeDialog.vue'
import { distributorErrorText, usd } from './utils'
import { formatRenewal } from '@/components/distribution/renewal'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const search = ref('')
const items = ref<DistributorView[]>([])
const pagination = reactive({ page: 1, page_size: 20, total: 0 })

const formShow = ref(false)
const formMode = ref<'certify' | 'edit'>('certify')
const bindShow = ref(false)
const current = ref<DistributorView | null>(null)

async function reload(resetPage = false) {
  if (resetPage) pagination.page = 1
  loading.value = true
  try {
    const res = await distributorsAdminAPI.listDistributors({
      search: search.value.trim() || undefined,
      page: pagination.page,
      page_size: pagination.page_size,
    })
    items.value = res.items
    pagination.total = res.total
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.loadFailed')))
  } finally {
    loading.value = false
  }
}

function onPage(p: number) {
  pagination.page = p
  reload()
}
function onPageSize(s: number) {
  pagination.page_size = s
  pagination.page = 1
  reload()
}

function openCertify() {
  current.value = null
  formMode.value = 'certify'
  formShow.value = true
}
function openEdit(d: DistributorView) {
  current.value = d
  formMode.value = 'edit'
  formShow.value = true
}
function openBind(d: DistributorView) {
  current.value = d
  bindShow.value = true
}
function onSaved() {
  formShow.value = false
  reload()
}
function onBound() {
  bindShow.value = false
  reload()
}

const busy = reactive(new Set<number>())
const confirmTarget = ref<DistributorView | null>(null)
const disableMessage = computed(() => {
  const d = confirmTarget.value
  if (!d) return ''
  const key = d.child_count > 0 ? 'disableWithChildren' : 'disableMessage'
  return t(`admin.distribution.distributors.${key}`, { email: d.email, count: d.child_count })
})

function onToggle(d: DistributorView, enabled: boolean) {
  if (busy.has(d.user_id)) return
  if (enabled) void setStatus(d, 'active')
  else confirmTarget.value = d
}

function confirmDisable() {
  const d = confirmTarget.value
  confirmTarget.value = null
  if (d) void setStatus(d, 'suspended')
}

// 开关状态只在后端确认后（重新拉取列表）才改变。
async function setStatus(d: DistributorView, status: DistributorStatus) {
  if (busy.has(d.user_id)) return
  busy.add(d.user_id)
  try {
    await distributorsAdminAPI.setStatus(d.user_id, status)
    appStore.showSuccess(t('admin.distribution.saved'))
    await reload()
  } catch (err) {
    appStore.showError(
      distributorErrorText(t, extractApiErrorCode(err), extractApiErrorMessage(err, ''), t('admin.distribution.saveFailed'))
    )
  } finally {
    busy.delete(d.user_id)
  }
}

async function copyLink(d: DistributorView) {
  const link = `${location.origin}/register?aff=${d.aff_code}`
  try {
    await navigator.clipboard.writeText(link)
    appStore.showSuccess(t('admin.distribution.distributors.linkCopied'))
  } catch {
    appStore.showError(t('admin.distribution.distributors.copyFailed'))
  }
}

onMounted(() => reload())
</script>
