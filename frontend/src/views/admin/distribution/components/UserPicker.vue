<template>
  <div class="space-y-2">
    <div class="flex gap-2">
      <input
        v-model="query"
        type="text"
        class="input flex-1"
        data-testid="user-picker-input"
        :placeholder="placeholder"
        @keyup.enter="search"
      />
      <button type="button" class="btn btn-secondary" data-testid="user-picker-search" :disabled="searching" @click="search">
        {{ t('common.search') }}
      </button>
    </div>
    <ul v-if="results.length" class="max-h-40 divide-y divide-gray-100 overflow-y-auto rounded border border-gray-200 text-sm dark:divide-dark-700 dark:border-dark-700">
      <li
        v-for="u in results"
        :key="u.id"
        class="cursor-pointer px-3 py-2 hover:bg-gray-50 dark:hover:bg-dark-700"
        data-testid="user-picker-option"
        @click="pick(u)"
      >
        {{ u.email }}<span v-if="u.username" class="ml-2 text-xs text-gray-500">{{ u.username }}</span>
      </li>
    </ul>
    <p v-else-if="searched" class="text-xs text-gray-500" data-testid="user-picker-empty">{{ t('admin.distribution.userPicker.noResult') }}</p>
    <p v-if="selected" class="text-sm text-primary-600 dark:text-primary-400" data-testid="user-picker-selected">
      {{ t('admin.distribution.userPicker.selected', { email: selected.email }) }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { list as listUsers } from '@/api/admin/users'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

export interface PickedUser {
  id: number
  email: string
  username?: string
}

defineProps<{ placeholder?: string }>()
const emit = defineEmits<{ (e: 'select', user: PickedUser): void }>()

const { t } = useI18n()
const appStore = useAppStore()
const query = ref('')
const results = ref<PickedUser[]>([])
const selected = ref<PickedUser | null>(null)
const searching = ref(false)
const searched = ref(false)

async function search() {
  const keyword = query.value.trim()
  if (!keyword) return
  searching.value = true
  try {
    const res = await listUsers(1, 10, { search: keyword })
    results.value = res.items
    searched.value = true
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.loadFailed')))
  } finally {
    searching.value = false
  }
}

function pick(u: PickedUser) {
  selected.value = u
  results.value = []
  emit('select', u)
}
</script>
