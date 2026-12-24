<template>
  <div>
    <div class="page-header">
      <h1 class="page-title">关于</h1>
      <v-btn color="primary" variant="tonal" prepend-icon="mdi-key-change" @click="appStore.passwordDialogOpen = true">修改密码</v-btn>
    </div>

    <div class="about-page">
      <section class="about-intro" aria-labelledby="about-name">
        <img class="about-logo" src="/login-logo.webp" alt="卷娘 Logo" width="128" height="128" />
        <div class="about-intro-copy">
          <p class="about-eyebrow">卷娘 · QQ 聊天机器人</p>
          <h2 id="about-name">JuanNiang-Neo</h2>
          <p class="about-description">由红岩网校工作室开发的智能聊天机器人，以 Go 与 Eino 构建 Agent，通过 OneBot11 连接 QQ 群聊与私聊。</p>
          <div class="about-links">
            <v-btn href="https://docs.juan.team" target="_blank" rel="noopener noreferrer" variant="tonal" color="primary" prepend-icon="mdi-book-open-page-variant-outline">使用文档</v-btn>
            <v-btn :href="repositoryURL" target="_blank" rel="noopener noreferrer" variant="text" prepend-icon="mdi-github">项目仓库</v-btn>
          </div>
        </div>
      </section>

      <section class="about-features" aria-label="主要能力">
        <div v-for="feature in features" :key="feature.title" class="about-feature">
          <v-icon :icon="feature.icon" color="primary" size="23" aria-hidden="true" />
          <div><h3>{{ feature.title }}</h3><p>{{ feature.description }}</p></div>
        </div>
      </section>

      <section class="about-contributors" aria-labelledby="contributors-title">
        <div class="about-section-heading">
          <h2 id="contributors-title">贡献者 <span>{{ contributors.length }}</span></h2>
          <a :href="repositoryURL + '/graphs/contributors'" target="_blank" rel="noopener noreferrer">GitHub 贡献记录 <v-icon icon="mdi-arrow-top-right" size="15" aria-hidden="true" /></a>
        </div>
        <ul class="contributors-list">
          <li v-for="person in contributors" :key="person.login">
            <a class="contributor" :href="person.url" target="_blank" rel="noopener noreferrer" :aria-label="person.login + ' 的 GitHub 主页'">
              <span class="contributor-avatar" aria-hidden="true">
                <img v-if="!failedAvatars.has(person.login)" :src="person.avatar" alt="" width="44" height="44" loading="lazy" @error="failedAvatars.add(person.login)" />
                <v-icon v-else icon="mdi-account-outline" size="25" />
              </span>
              <span class="contributor-info">
                <span class="contributor-name">{{ person.login }}</span>
                <span class="contributor-count">{{ person.contributions.toLocaleString('zh-CN') }} 次提交{{ person.type === 'Bot' ? ' · Bot' : '' }}</span>
              </span>
            </a>
          </li>
        </ul>
      </section>

      <section class="about-studio" aria-labelledby="studio-name">
        <a href="https://redrock.team/" target="_blank" rel="noopener noreferrer" aria-label="红岩网校工作室官网">
          <img src="/banner_2.png" class="studio-logo" alt="REDROCK" width="180" height="38" />
        </a>
        <div>
          <h2 id="studio-name">重庆邮电大学红岩网校工作室</h2>
          <p>卷娘由红岩网校工作室开发与维护，为校园交流提供对话、信息服务与群内协作能力。</p>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive } from 'vue'
import { useAppStore } from '@/stores/app'
import snapshot from '@/data/contributors.json'

const appStore = useAppStore()
const repositoryURL = `https://github.com/${snapshot.repository}`
const contributors = snapshot.contributors
const failedAvatars = reactive(new Set<string>())
const features = [
  { icon: 'mdi-forum-outline', title: '聊天与工具', description: '多模型对话、知识检索与工具调用。' },
  { icon: 'mdi-brain', title: 'Memory V2', description: '按聊天区域隔离记忆，延续对话中的事实与经验。' },
  { icon: 'mdi-puzzle-outline', title: '插件与自动化', description: 'Lua 插件、Webhook、定时任务与群管理。' },
  { icon: 'mdi-chart-line', title: '交互与统计', description: '交互审计、证据追踪、会话趋势与词云。' },
]
</script>

<style scoped>
.about-page { max-width: 1080px; margin-inline: auto; padding: 22px 8px 36px; }
.about-intro { display: flex; align-items: center; gap: 34px; }
.about-logo { width: 128px; height: 128px; flex-shrink: 0; object-fit: contain; }
.about-intro-copy { max-width: 740px; min-width: 0; }
.about-eyebrow { color: rgb(var(--v-theme-primary)); font-size: 0.875rem; font-weight: 600; margin-bottom: 5px; }
.about-intro h2 { font-size: clamp(1.8rem, 3vw, 2.35rem); line-height: 1.25; letter-spacing: -0.04em; font-weight: 700; }
.about-description { max-width: 680px; margin-top: 15px; color: rgb(var(--v-theme-on-surface-variant)); line-height: 1.9; }
.about-links { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 22px; }
.about-features { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 26px; margin-block: 52px 48px; }
.about-feature { display: flex; gap: 12px; align-items: flex-start; }
.about-feature > .v-icon { margin-top: 2px; flex-shrink: 0; }
.about-feature h3 { font-size: 0.95rem; font-weight: 600; margin-bottom: 8px; }
.about-feature p, .about-studio p { font-size: 0.875rem; line-height: 1.8; color: rgb(var(--v-theme-on-surface-variant)); }
.about-section-heading { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 14px; margin-bottom: 22px; }
.about-section-heading h2 { display: flex; align-items: baseline; gap: 10px; font-size: 1.15rem; font-weight: 600; }
.about-section-heading h2 span { font-size: 0.875rem; font-weight: 400; color: rgb(var(--v-theme-on-surface-variant)); }
.about-section-heading > a { font-size: 0.875rem; color: rgb(var(--v-theme-primary)); text-decoration: none; }
.about-section-heading > a:hover { text-decoration: underline; }
.contributors-list { list-style: none; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 22px 28px; margin: 0; padding: 0; }
.contributors-list li { min-width: 0; }
.contributor { display: flex; align-items: center; gap: 12px; color: inherit; text-decoration: none; width: fit-content; max-width: 100%; border-radius: 6px; }
.contributor-avatar { display: grid; place-items: center; width: 44px; height: 44px; flex-shrink: 0; border-radius: 50%; overflow: hidden; background: rgb(var(--v-theme-surface-variant)); color: rgb(var(--v-theme-on-surface-variant)); }
.contributor-avatar img { width: 100%; height: 100%; object-fit: cover; }
.contributor-info { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.contributor-name { font-size: 0.9rem; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.contributor:hover .contributor-name { color: rgb(var(--v-theme-primary)); text-decoration: underline; }
.contributor-count { font-size: 0.75rem; color: rgb(var(--v-theme-on-surface-variant)); }
.about-studio { display: flex; align-items: center; gap: 30px; margin-top: 54px; }
.about-studio > a { flex-shrink: 0; }
.studio-logo { display: block; width: 180px; height: auto; }
.about-studio h2 { font-size: 0.95rem; font-weight: 600; margin-bottom: 6px; }
@media (max-width: 1100px) {
  .about-features { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 24px 32px; }
}
@media (max-width: 600px) {
  .about-page { padding: 12px 0 24px; }
  .about-intro { align-items: flex-start; flex-direction: column; gap: 18px; }
  .about-logo { width: 100px; height: 100px; }
  .about-features { grid-template-columns: 1fr; margin-block: 34px; }
  .contributors-list { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 22px 16px; }
  .contributor { gap: 9px; }
  .contributor-avatar { width: 36px; height: 36px; }
  .contributor-name { font-size: 0.8125rem; }
  .about-studio { align-items: flex-start; flex-direction: column; gap: 18px; margin-top: 38px; }
  .studio-logo { width: 156px; }
}
</style>
