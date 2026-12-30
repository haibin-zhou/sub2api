<template>
  <div class="card min-w-0 overflow-hidden" data-testid="review-list">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-3 dark:border-dark-700">
      <div class="flex flex-wrap items-center gap-2">
        <span v-if="title" class="mr-2 font-medium">{{ title }}</span>
        <button
          v-for="s in STATUSES"
          :key="s"
          type="button"
          class="btn px-3 py-1.5 text-sm"
          :class="status === s ? 'btn-primary' : 'btn-secondary'"
          :data-testid="`review-tab-${s}`"
          @click="setStatus(s)"
        >
          {{ t(`sales.reviewStatus.${s}`) }}
        </button>
      </div>
      <div class="flex w-full flex-wrap items-center gap-2 sm:w-auto">
        <label v-if="admin" class="flex items-center gap-1.5 text-sm text-gray-600 dark:text-gray-300">
          <input v-model="unassigned" type="checkbox" data-testid="review-unassigned" @change="reload(true)" />
          {{ t('sales.reviews.onlyUnassigned') }}
        </label>
        <input
          v-model="keyword"
          type="search"
          class="input min-w-0 flex-1 sm:w-56"
          :placeholder="t('sales.reviews.search')"
          data-testid="review-search"
          @keyup.enter="reload(true)"
        />
        <button type="button" class="btn btn-secondary" @click="reload(true)">{{ t('common.search') }}</button>
      </div>
    </div>

    <div v-if="loading && !items.length" class="flex justify-center py-8"><LoadingSpinner /></div>
    <div v-else-if="loadError" class="p-6 text-center text-sm text-red-600 dark:text-red-400" data-testid="review-error">
      {{ t('sales.loadFailed') }}
      <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="reload()">{{ t('sales.retry') }}</button>
    </div>
    <div v-else-if="!items.length" class="p-8 text-center text-sm text-gray-500" data-testid="review-empty">{{ t('sales.reviews.empty') }}</div>
    <ul v-else class="divide-y divide-gray-100 dark:divide-dark-700">
      <li v-for="r in items" :key="r.user_id" class="space-y-3 px-5 py-4 text-sm" :data-testid="`review-row-${r.user_id}`">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <div class="break-all font-medium">{{ r.email }}</div>
            <div class="break-all text-xs text-gray-500 dark:text-gray-400">{{ t('sales.wechat') }}: {{ r.wechat || '-' }}</div>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <span v-if="r.auto_approved" class="text-xs text-gray-500 dark:text-gray-400">{{ t('sales.reviews.autoApproved') }}</span>
            <button
              v-if="r.status !== 'approved'"
              type="button"
              class="btn btn-primary px-3 py-1.5 text-xs"
              data-testid="review-approve"
              @click="openApprove(r)"
            >
              {{ t('sales.reviews.approve') }}
            </button>
            <button
              v-if="r.status === 'pending'"
              type="button"
              class="btn btn-secondary px-3 py-1.5 text-xs"
              data-testid="review-reject"
              @click="openReject(r)"
            >
              {{ t('sales.reviews.reject') }}
            </button>
          </div>
        </div>
        <dl class="grid grid-cols-2 gap-x-4 gap-y-2 lg:grid-cols-4">
          <div class="min-w-0">
            <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('sales.columns.owner') }}</dt>
            <dd class="break-all" :class="{ 'text-amber-600 dark:text-amber-400': !r.owner_id }">{{ ownerText(r) }}</dd>
          </div>
          <div class="min-w-0">
            <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('sales.reviews.inviter') }}</dt>
            <dd class="break-all">{{ r.inviter_email || '-' }}</dd>
            <dd v-if="r.invite_code" class="break-all text-xs text-gray-500">{{ r.invite_code }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('sales.reviews.submittedAt') }}</dt>
            <dd>{{ r.submitted_at ? formatDateTime(r.submitted_at) : '-' }}</dd>
          </div>
          <div v-if="r.reviewed_at" class="min-w-0">
            <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('sales.reviews.reviewedAt') }}</dt>
            <dd>{{ formatDateTime(r.reviewed_at) }}</dd>
            <dd class="break-all text-xs text-gray-500">{{ r.reviewed_by_name }}</dd>
          </div>
        </dl>
        <p v-if="r.status === 'rejected' && r.reject_reason" class="break-all text-xs text-red-600 dark:text-red-400" data-testid="review-reject-reason">
          {{ t('sales.reviews.rejectReason') }}: {{ r.reject_reason }}
        </p>
      </li>
    </ul>
    <Pagination
      v-if="pagination.total > 0"
      :page="pagination.page"
      :total="pagination.total"
      :page-size="pagination.page_size"
      @update:page="onPage"
      @update:pageSize="onPageSize"
    />

    <BaseDialog :show="!!approving" :title="t('sales.reviews.approveTitle')" width="narrow" @close="approving = null">
      <form id="approve-form" class="space-y-4" data-testid="approve-dialog" @submit.prevent="submitApprove">
        <p class="break-all text-sm text-gray-700 dark:text-gray-300">{{ approving?.email }}</p>
        <div>
          <label class="input-label">{{ t('sales.columns.owner') }}</label>
          <Select v-model="approveOwner" :options="approveOptions" searchable :placeholder="t('sales.owner.select')" data-testid="approve-owner" />
        </div>
        <p v-if="approving && !approving.owner_id" class="text-xs text-amber-700 dark:text-amber-300">{{ t('sales.reviews.ownerRequired') }}</p>
      </form>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" @click="approving = null">{{ t('common.cancel') }}</button>
          <button type="submit" form="approve-form" class="btn btn-primary" data-testid="approve-confirm" :disabled="busy || approveOwner === ''">
            {{ t('sales.reviews.approveConfirm') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <BaseDialog :show="!!rejecting" :title="t('sales.reviews.rejectTitle')" width="narrow" @close="rejecting = null">
      <form id="reject-form" class="space-y-3" data-testid="reject-dialog" @submit.prevent="submitReject">
        <p class="break-all text-sm text-gray-700 dark:text-gray-300">{{ rejecting?.email }}</p>
        <label class="input-label" for="reject-reason">{{ t('sales.reviews.rejectReason') }}</label>
        <textarea id="reject-reason" v-model="reason" class="input" rows="3" maxlength="200" data-testid="reject-reason-input"></textarea>
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('sales.reviews.rejectHint') }}</p>
      </form>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" @click="rejecting = null">{{ t('common.cancel') }}</button>
          <button type="submit" form="reject-form" class="btn btn-danger" data-testid="reject-confirm" :disabled="busy || !reason.trim()">
            {{ t('sales.reviews.reject') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import type { ReviewItem, ReviewStatus } from '@/api/sales'
import type { OwnerChoice, ReviewAdapter } from './types'

const STATUSES: ReviewStatus[] = ['pending', 'approved', 'rejected']

const props = defineProps<{
  adapter: ReviewAdapter
  admin?: boolean
  title?: string
  initialKeyword?: string
}>()
const emit = defineEmits<{ changed: [] }>()

const { t } = useI18n()
const appStore = useAppStore()

const items = ref<ReviewItem[]>([])
const loading = ref(false)
const loadError = ref(false)
const busy = ref(false)
const status = ref<ReviewStatus>('pending')
const keyword = ref(props.initialKeyword || '')
const unassigned = ref(false)
const pagination = reactive({ page: 1, page_size: 20, total: 0 })

const owners = ref<OwnerChoice[]>([])
const approving = ref<ReviewItem | null>(null)
const approveOwner = ref<number | string>('')
const rejecting = ref<ReviewItem | null>(null)
const reason = ref('')
let sequence = 0

const showError = (err: unknown, fallback: string) =>
  appStore.showError(extractI18nErrorMessage(err, t, 'sales.errors', t(fallback)))

async function reload(resetPage = false) {
  if (resetPage) pagination.page = 1
  const current = ++sequence
  loading.value = true
  try {
    const res = await props.adapter.list({
      status: status.value,
      keyword: keyword.value.trim() || undefined,
      unassigned: unassigned.value || undefined,
      page: pagination.page,
      page_size: pagination.page_size
    })
    if (current !== sequence) return
    items.value = res.items || []
    pagination.total = res.total
    loadError.value = false
    // 处理完最后一页的最后一条后回到前一页
    if (!items.value.length && pagination.page > 1) {
      pagination.page -= 1
      await reload()
    }
  } catch (err) {
    if (current !== sequence) return
    loadError.value = true
    showError(err, 'sales.loadFailed')
  } finally {
    if (current === sequence) loading.value = false
  }
}

function setStatus(value: ReviewStatus) {
  status.value = value
  items.value = []
  void reload(true)
}

function onPage(page: number) {
  pagination.page = page
  void reload()
}

function onPageSize(size: number) {
  pagination.page_size = size
  void reload(true)
}

const ownerText = (r: ReviewItem) => {
  if (!r.owner_id) return t('sales.owner.unassigned')
  if (r.manager_id && r.manager_id !== r.owner_id) return `${r.owner_name} (${r.manager_name})`
  return r.owner_name
}

const approveOptions = computed(() => {
  const list: { value: number | string; label: string }[] = owners.value
    .filter((o) => o.id !== approving.value?.user_id && o.id !== approving.value?.owner_id)
    .map((o) => ({ value: o.id, label: o.level === 2 ? t('sales.owner.level2Option', { name: o.name }) : o.name }))
  if (approving.value?.owner_id) {
    list.unshift({ value: 'keep', label: t('sales.reviews.keepOwner', { name: approving.value.owner_name }) })
  }
  return list
})

async function openApprove(r: ReviewItem) {
  approving.value = r
  approveOwner.value = r.owner_id ? 'keep' : ''
  try {
    owners.value = await props.adapter.loadOwners()
  } catch (err) {
    showError(err, 'sales.owner.loadFailed')
  }
}

function openReject(r: ReviewItem) {
  rejecting.value = r
  reason.value = ''
}

async function act(run: () => Promise<unknown>, success: string, done: () => void) {
  if (busy.value) return
  busy.value = true
  try {
    await run()
    appStore.showSuccess(t(success))
    done()
    emit('changed')
    await reload()
  } catch (err) {
    showError(err, 'sales.saveFailed')
    // 可能已被别人处理，关闭弹窗并刷新列表
    if ((err as { reason?: string; code?: string })?.reason === 'REVIEW_ALREADY_HANDLED' || (err as { code?: string })?.code === 'REVIEW_ALREADY_HANDLED') {
      done()
      await reload()
    }
  } finally {
    busy.value = false
  }
}

function submitApprove() {
  const target = approving.value
  if (!target || approveOwner.value === '') return
  const ownerId = approveOwner.value === 'keep' ? undefined : Number(approveOwner.value)
  void act(
    () => props.adapter.approve(target.user_id, ownerId),
    'sales.reviews.approved',
    () => (approving.value = null)
  )
}

function submitReject() {
  const target = rejecting.value
  const text = reason.value.trim()
  if (!target || !text) return
  void act(
    () => props.adapter.reject(target.user_id, text),
    'sales.reviews.rejected',
    () => (rejecting.value = null)
  )
}

onMounted(() => void reload())
</script>
