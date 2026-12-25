<template>
  <div class="mt-3 space-y-3 border-t border-gray-200 pt-3 dark:border-dark-600">
    <label class="flex items-center gap-2 text-sm font-medium">
      <Toggle v-model="disableOnDegraded" data-testid="disable-on-degraded" />
      {{ t('admin.scheduledTests.disableOnDegraded') }}
    </label>
    <p v-if="disableOnDegraded" class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.scheduledTests.degradedHint') }}</p>
    <div v-if="disableOnDegraded">
      <Input :model-value="webhook" type="url" autocomplete="off" data-testid="degraded-webhook"
        @update:model-value="webhook = $event.trim() ? $event : undefined"
        :label="t('admin.scheduledTests.webhook')" :hint="t('admin.scheduledTests.webhookHint')"
        :placeholder="keepSaved ? t('admin.scheduledTests.webhookSaved') : 'https://example.com/hooks/accounts'" />
      <button v-if="configured" type="button" class="mt-1 text-xs text-primary-600 dark:text-primary-400"
        @click="webhook = keepSaved ? '' : undefined">
        {{ t(keepSaved ? 'admin.scheduledTests.webhookClear' : 'admin.scheduledTests.webhookKeep') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Input from '@/components/common/Input.vue'
import Toggle from '@/components/common/Toggle.vue'

const { t } = useI18n()
const props = defineProps<{ configured?: boolean }>()
const disableOnDegraded = defineModel<boolean>('disableOnDegraded', { required: true })
const webhook = defineModel<string>('webhook')
const keepSaved = computed(() => props.configured && webhook.value === undefined)
</script>
