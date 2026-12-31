<script setup lang="ts">
import { shallowRef } from 'vue'
import { RequestError } from '@/api/client'
import { changePassword } from '@/api/library'

const props = defineProps<{
  csrfToken: string
  username: string
  labels: Record<string, string>
}>()

const currentPassword = shallowRef('')
const newPassword = shallowRef('')
const confirmPassword = shallowRef('')
const busy = shallowRef(false)
const error = shallowRef('')
const success = shallowRef(false)

async function submit() {
  error.value = ''
  success.value = false
  if (newPassword.value !== confirmPassword.value) {
    error.value = props.labels.passwordMismatch
    return
  }
  busy.value = true
  try {
    await changePassword(props.csrfToken, currentPassword.value, newPassword.value)
    currentPassword.value = ''
    newPassword.value = ''
    confirmPassword.value = ''
    success.value = true
  } catch (caught) {
    if (caught instanceof RequestError && caught.code === 'invalid_current_password') {
      error.value = props.labels.invalidCurrentPassword
    } else if (caught instanceof RequestError && caught.code === 'invalid_password') {
      error.value = props.labels.invalidNewPassword
    } else {
      error.value = caught instanceof Error ? caught.message : props.labels.passwordChangeFailed
    }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="card account-card">
    <div class="section-heading">
      <div>
        <p class="eyebrow">{{ labels.account }}</p>
        <h2>{{ labels.changePassword }}</h2>
      </div>
      <span class="spec-pill">{{ username }}</span>
    </div>
    <form class="account-form" @submit.prevent="submit">
      <label class="field-label" for="current-password">{{ labels.currentPassword }}</label>
      <input id="current-password" v-model="currentPassword" class="input-control" type="password" autocomplete="current-password" required />
      <label class="field-label" for="new-password">{{ labels.newPassword }}</label>
      <input id="new-password" v-model="newPassword" class="input-control" type="password" autocomplete="new-password" minlength="12" required />
      <label class="field-label" for="confirm-password">{{ labels.confirmPassword }}</label>
      <input id="confirm-password" v-model="confirmPassword" class="input-control" type="password" autocomplete="new-password" minlength="12" required />
      <p v-if="error" class="form-error" role="alert">{{ error }}</p>
      <p v-if="success" class="form-success" role="status">{{ labels.passwordChanged }}</p>
      <button class="btn btn-primary" type="submit" :disabled="busy">
        {{ busy ? labels.saving : labels.changePassword }}
      </button>
    </form>
  </section>
</template>

<style scoped>
.account-card { max-width: 42rem; }
.section-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 1rem; }
.section-heading h2 { margin: 0.25rem 0 0; }
.account-form { display: grid; gap: 0.65rem; max-width: 28rem; margin-top: 1.5rem; }
.account-form .input-control { min-height: 44px; }
.account-form .btn { height: 44px; }
.form-success { color: var(--color-success, #7bd88f); }
</style>
