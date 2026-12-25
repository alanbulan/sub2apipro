<template>
  <div>
    <Input v-if="interval" v-model="minutes" type="number" data-testid="probe-minutes"
      :label="t('admin.scheduledTests.intervalMinutes')" />
    <template v-else>
      <label class="mb-1 flex items-center gap-1 text-xs font-medium text-gray-600 dark:text-gray-400">
        {{ t('admin.scheduledTests.cronExpression') }}
        <HelpTooltip>
          <template #trigger>
            <span class="inline-flex h-4 w-4 cursor-help items-center justify-center rounded-full border border-gray-400/70 text-[10px] font-semibold text-gray-400 transition-colors hover:border-primary-500 hover:text-primary-600 dark:border-gray-500 dark:text-gray-500 dark:hover:border-primary-400 dark:hover:text-primary-400">
              ?
            </span>
          </template>
          <div class="space-y-1.5">
            <p class="font-medium">{{ t('admin.scheduledTests.cronTooltipTitle') }}</p>
            <p>{{ t('admin.scheduledTests.cronTooltipMeaning') }}</p>
            <p>{{ t('admin.scheduledTests.cronTooltipExampleEvery30Min') }}</p>
            <p>{{ t('admin.scheduledTests.cronTooltipExampleHourly') }}</p>
            <p>{{ t('admin.scheduledTests.cronTooltipExampleDaily') }}</p>
            <p>{{ t('admin.scheduledTests.cronTooltipExampleWeekly') }}</p>
            <p>{{ t('admin.scheduledTests.cronTooltipRange') }}</p>
          </div>
        </HelpTooltip>
      </label>
      <Input
        v-model="cron"
        :placeholder="'*/30 * * * *'"
        :hint="t('admin.scheduledTests.cronHelp')"
      />
    </template>
    <button v-if="probe" type="button" class="mt-1 text-xs text-primary-600 dark:text-primary-400"
      @click="cron = interval ? '*/30 * * * *' : '@every 30m'">
      {{ t(interval ? 'admin.scheduledTests.useCron' : 'admin.scheduledTests.useMinutes') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Input from '@/components/common/Input.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'

const { t } = useI18n()
defineProps<{ probe: boolean }>()
const cron = defineModel<string>({ required: true })
const interval = computed(() => cron.value.startsWith('@every ') && cron.value.endsWith('m'))
const minutes = computed({
  get: () => cron.value.slice('@every '.length, -1),
  set: (value: string) => { cron.value = '@every ' + value + 'm' }
})
</script>
