<template>
  <main class="login-page">
    <div class="login-theme-switch"><ThemeModeMenu /></div>
    <div class="login-shell">
      <div class="login-brand">
        <img src="/login-logo.webp" alt="" width="1024" height="1024" />
        <span class="brand-wordmark login-wordmark">JuanNiang-Neo</span>
      </div>

      <section class="auth-panel" aria-labelledby="login-title">
        <div class="auth-card">
          <h1 id="login-title" class="mb-6">登录控制台</h1>
          <v-form @submit.prevent="handleLogin">
            <v-text-field
              v-model="username" label="用户名" autocomplete="username" variant="outlined"
              :error-messages="submitted && !username ? '请输入用户名' : undefined"
              prepend-inner-icon="mdi-account-outline" class="mb-2"
            />
            <v-text-field
              v-model="password" label="密码" autocomplete="current-password" variant="outlined"
              :type="showPwd ? 'text' : 'password'"
              :error-messages="submitted && !password ? '请输入密码' : undefined"
              prepend-inner-icon="mdi-lock-outline"
            >
              <template #append-inner>
                <v-btn
                  :icon="showPwd ? 'mdi-eye-off' : 'mdi-eye'" :aria-label="showPwd ? '隐藏密码' : '显示密码'"
                  :aria-pressed="showPwd" size="small" variant="text" type="button" @click="showPwd = !showPwd"
                />
              </template>
            </v-text-field>
            <v-alert v-if="errorMsg" type="error" variant="tonal" density="compact" class="mb-4">
              {{ errorMsg }}
            </v-alert>
            <v-btn type="submit" color="primary" variant="flat" block size="large" :loading="loading">登录</v-btn>
          </v-form>
        </div>
      </section>
    </div>
  </main>
</template>

<script setup lang="ts">
import { isAxiosError } from 'axios'
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import ThemeModeMenu from '@/components/shared/ThemeModeMenu.vue'

const router = useRouter()
const authStore = useAuthStore()
const username = ref('')
const password = ref('')
const showPwd = ref(false)
const submitted = ref(false)
const loading = ref(false)
const errorMsg = ref('')

async function handleLogin() {
  if (loading.value) return
  submitted.value = true
  errorMsg.value = ''
  if (!username.value || !password.value) return
  loading.value = true
  try {
    await authStore.login(username.value, password.value)
    const target = authStore.returnUrl
    authStore.returnUrl = null
    await router.push(target?.startsWith('/') && !target.startsWith('//') && target !== '/login' ? target : '/dashboard')
  } catch (error: unknown) {
    errorMsg.value = isAxiosError(error) && typeof error.response?.data?.info === 'string'
      ? error.response.data.info
      : error instanceof Error ? error.message : '登录失败'
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.login-page {
  display: grid;
  place-items: center;
  min-height: 100dvh;
  padding: 64px 24px 32px;
  position: relative;
  background: rgb(var(--v-theme-background));
}

.login-page::before {
  content: "";
  position: absolute;
  inset: 0;
  background-color: rgb(var(--v-theme-primary));
  -webkit-mask: url("/login-pattern.svg") 0 0 / 420px 320px repeat;
  mask: url("/login-pattern.svg") 0 0 / 420px 320px repeat;
  opacity: 0.28;
  pointer-events: none;
}
:global(html[data-theme='dark'] .login-page::before) { opacity: 0.3; }
.login-shell { position: relative; }
.login-theme-switch {
  z-index: 1;
  position: absolute;
  inset-block-start: 16px;
  inset-inline-end: 20px;
}

.login-shell {
  display: grid;
  grid-template-columns: 1fr 1fr;
  width: min(100%, 880px);
  min-height: 470px;
  border: 1px solid rgba(var(--v-theme-on-surface), 0.12);
  border-radius: 20px;
  overflow: hidden;
  background: rgb(var(--v-theme-surface));
  box-shadow: 0 12px 32px rgba(var(--v-theme-on-surface), 0.07);
}

.login-brand {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 18px;
  padding: 32px;
  background: radial-gradient(ellipse at 48% 40%, rgba(var(--v-theme-primary), 0.19), transparent 72%),
    rgb(var(--v-theme-surface-variant));
  color: rgb(var(--v-theme-on-surface));
  font-size: clamp(1.3rem, 2.3vw, 1.8rem);
  font-weight: 700;
}

.login-brand img {
  display: block;
  width: min(100%, 230px);
  height: auto;
}

.login-wordmark {
  display: inline-block;
  padding: 0 0.08em 0.12em;
  max-width: 100%;
  font-size: clamp(2.2rem, 3.4vw, 2.8rem);
  line-height: 1.15;
}

.auth-panel {
  display: grid;
  align-items: center;
  padding: clamp(24px, 5vw, 56px);
  min-width: 0;
}

.auth-card h1 {
  font-size: 1.6rem;
  line-height: 1.3;
}

@media (max-width: 680px) {
  .login-page { padding: 56px 16px 24px; }
  .login-shell { grid-template-columns: 1fr; min-height: 0; max-width: 420px; }
  .login-brand { flex-direction: row; gap: 12px; padding: 18px 24px; }
  .login-brand img { width: 56px; }
  .login-wordmark { font-size: clamp(1.5rem, 7.2vw, 1.85rem); letter-spacing: 0.005em; }
  .auth-panel { padding: 24px; }
}
</style>
