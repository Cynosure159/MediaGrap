import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import SettingsAccount from './SettingsAccount.vue'
import * as api from '@/api/library'
import { RequestError } from '@/api/client'

vi.mock('@/api/library', async () => {
  const actual = await vi.importActual<typeof import('@/api/library')>('@/api/library')
  return { ...actual, changePassword: vi.fn() }
})

const labels = {
  account: 'Administrator account',
  changePassword: 'Change password',
  currentPassword: 'Current password',
  newPassword: 'New password',
  confirmPassword: 'Confirm new password',
  passwordMismatch: 'New passwords do not match',
  invalidCurrentPassword: 'The current password is incorrect',
  invalidNewPassword: 'The new password must be 12 to 256 characters',
  passwordChangeFailed: 'Unable to change password',
  passwordChanged: 'Password changed',
  saving: 'Saving…',
}

describe('SettingsAccount', () => {
  it('validates matching passwords before sending', async () => {
    const wrapper = mount(SettingsAccount, { props: { csrfToken: 'csrf', username: 'admin', labels } })
    await wrapper.find('#current-password').setValue('current-password')
    await wrapper.find('#new-password').setValue('new-password-123')
    await wrapper.find('#confirm-password').setValue('different-password')
    await wrapper.find('form').trigger('submit')
    expect(wrapper.find('[role=alert]').text()).toBe(labels.passwordMismatch)
    expect(api.changePassword).not.toHaveBeenCalled()
  })

  it('changes the password with the session CSRF token', async () => {
    vi.mocked(api.changePassword).mockResolvedValue(undefined)
    const wrapper = mount(SettingsAccount, { props: { csrfToken: 'csrf', username: 'admin', labels } })
    await wrapper.find('#current-password').setValue('current-password')
    await wrapper.find('#new-password').setValue('new-password-123')
    await wrapper.find('#confirm-password').setValue('new-password-123')
    await wrapper.find('form').trigger('submit')
    expect(api.changePassword).toHaveBeenCalledWith('csrf', 'current-password', 'new-password-123')
    expect(wrapper.find('[role=status]').text()).toBe(labels.passwordChanged)
  })

  it('localizes a rejected new password', async () => {
    vi.mocked(api.changePassword).mockRejectedValue(new RequestError('password must be 12 to 256 characters', 400, 'invalid_password'))
    const wrapper = mount(SettingsAccount, { props: { csrfToken: 'csrf', username: 'admin', labels } })
    await wrapper.find('#current-password').setValue('current-password')
    await wrapper.find('#new-password').setValue('short')
    await wrapper.find('#confirm-password').setValue('short')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role=alert]').text()).toBe(labels.invalidNewPassword)
  })
})
