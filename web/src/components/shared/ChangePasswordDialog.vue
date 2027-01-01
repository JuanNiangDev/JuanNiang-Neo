<template>
  <v-dialog v-model="open" max-width="480" :persistent="saving" aria-labelledby="password-title">
    <v-card rounded="lg">
      <v-card-title id="password-title">修改密码</v-card-title>
      <v-form ref="form" @submit.prevent="save">
        <v-card-text>
          <v-text-field v-model="oldPassword" label="原密码" autocomplete="current-password" :rules="[required]" :disabled="saving" :type="showOld ? 'text' : 'password'">
            <template #append-inner><v-btn type="button" variant="text" size="small" :icon="showOld ? 'mdi-eye-off' : 'mdi-eye'" aria-label="显示或隐藏原密码" @click="showOld = !showOld" /></template>
          </v-text-field>
          <v-text-field v-model="newPassword" label="新密码" autocomplete="new-password" :rules="[required, v => v.length >= 8 || '至少 8 位']" :disabled="saving" :type="showNew ? 'text' : 'password'">
            <template #append-inner><v-btn type="button" variant="text" size="small" :icon="showNew ? 'mdi-eye-off' : 'mdi-eye'" aria-label="显示或隐藏新密码" @click="showNew = !showNew" /></template>
          </v-text-field>
          <v-text-field v-model="confirmPassword" label="确认新密码" autocomplete="new-password" :type="showNew ? 'text' : 'password'" :disabled="saving" :rules="[required, v => v === newPassword || '两次密码不一致']" />
          <v-alert v-if="error" type="error" variant="tonal" density="compact" role="alert">{{ error }}</v-alert>
          <p class="text-body-2 text-medium-emphasis mt-2">保存成功后需要重新登录。</p>
        </v-card-text>
        <v-card-actions><v-spacer /><v-btn :disabled="saving" @click="open = false">取消</v-btn><v-btn type="submit" color="primary" :loading="saving">保存</v-btn></v-card-actions>
      </v-form>
    </v-card>
  </v-dialog>
</template>
<script setup lang="ts">
import { useDialogFocus } from '@/composables/useDialogFocus'
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useToastStore } from '@/stores/toast'
const open = defineModel<boolean>({ default: false })
const auth = useAuthStore(), toast = useToastStore(), router = useRouter()
const form = ref(), oldPassword = ref(''), newPassword = ref(''), confirmPassword = ref('')
const showOld = ref(false), showNew = ref(false), saving = ref(false), error = ref('')
const required = (v: string) => !!v || '请填写此项'
watch(open, () => { if (!saving.value) { oldPassword.value = ''; newPassword.value = ''; confirmPassword.value = ''; error.value = ''; showOld.value = false; showNew.value = false; form.value?.resetValidation() } })
async function save() {
  if (saving.value) return
  saving.value = true
  try {
    if (!(await form.value?.validate())?.valid) return
    error.value = ''
    await auth.changePassword(oldPassword.value, newPassword.value)
    toast.success('密码已修改，请重新登录')
    auth.logout()
    open.value = false
    await router.replace('/login')
  } catch (e: any) { error.value = e?.response?.data?.info || e?.message || '修改失败' }
  finally { saving.value = false }
}

useDialogFocus(open)
</script>
