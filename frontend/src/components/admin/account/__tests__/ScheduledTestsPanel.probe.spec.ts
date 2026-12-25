import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { flushPromises, mount } from '@vue/test-utils'
import { adminAPI } from '@/api/admin'
import type { ScheduledTestPlan } from '@/types'
import ScheduledTestsPanel from '../ScheduledTestsPanel.vue'
import ProbeActionFields from '../ProbeActionFields.vue'

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))
vi.mock('@/api/admin', () => ({ adminAPI: { scheduledTests: {
  listByAccount: vi.fn(), listResults: vi.fn(), create: vi.fn(), update: vi.fn()
} } }))

const probe = { question_kind: 'state_probe', prompt: '', parallel_count: 1, reasoning_effort: 'medium' }
const plan = {
  id: 8, account_id: 42, enabled: true, model_id: 'fixture', cron_expression: '@every 7m',
  auto_recover: false, max_results: 100, pelican_config: probe,
  disable_on_degraded: true, degraded_webhook_configured: true,
  last_run_at: null, next_run_at: null, created_at: '', updated_at: ''
} satisfies ScheduledTestPlan

function mountProbe(plans: ScheduledTestPlan[]) {
  vi.mocked(adminAPI.scheduledTests.listByAccount).mockResolvedValue(plans)
  vi.mocked(adminAPI.scheduledTests.listResults).mockResolvedValue([])
  return mount(ScheduledTestsPanel, {
    props: { show: true, embedded: true, accountId: 42, defaultModel: 'fixture', modelOptions: [], pelicanConfig: probe },
    global: { stubs: { BaseDialog: true, ConfirmDialog: true, HelpTooltip: true, Icon: true, Toggle: true } }
  })
}

describe('scheduled probe actions', () => {
  beforeEach(() => { setActivePinia(createPinia()) })
  afterEach(() => { vi.clearAllMocks() })

  it('creates one state probe with a minute interval and HTTPS webhook', async () => {
    const wrapper = mountProbe([])
    await flushPromises()
    await wrapper.get('button.btn-primary').trigger('click')
    await wrapper.get('[data-testid="probe-minutes"] input').setValue('90')
    await wrapper.get('[data-testid="degraded-webhook"] input').setValue('https://notify.example.org/account')
    await (wrapper.vm as any).handleCreate()
    expect(adminAPI.scheduledTests.create).toHaveBeenCalledWith(expect.objectContaining({
      account_id: 42, cron_expression: '@every 90m', auto_recover: false,
      disable_on_degraded: true, degraded_webhook_url: 'https://notify.example.org/account', pelican_config: probe
    }))
    wrapper.unmount()
  })

  it('keeps saved URLs on edit, allows explicit removal and leaves existing plans opt-in', async () => {
    const wrapper = mountProbe([plan])
    vi.mocked(adminAPI.scheduledTests.update).mockResolvedValue(plan)
    await flushPromises()
    const vm = wrapper.vm as any
    vm.startEdit(plan)
    await vm.handleEdit()
    expect(vi.mocked(adminAPI.scheduledTests.update).mock.calls[0][1].degraded_webhook_url).toBeUndefined()
    vm.startEdit(plan)
    await flushPromises()
    await wrapper.getComponent(ProbeActionFields).get('button').trigger('click')
    await vm.handleEdit()
    expect(adminAPI.scheduledTests.update).toHaveBeenLastCalledWith(plan.id, expect.objectContaining({ degraded_webhook_url: '' }))
    vm.startEdit({ ...plan, disable_on_degraded: undefined, degraded_webhook_configured: undefined })
    await flushPromises()
    expect(wrapper.find('[data-testid="degraded-webhook"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
