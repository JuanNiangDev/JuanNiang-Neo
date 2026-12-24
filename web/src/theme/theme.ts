import type { ThemeDefinition } from 'vuetify'

// 深色主题
export const JuanNiangThemeDark: ThemeDefinition = {
  dark: true,
  colors: {
    'background': '#0b0d14',
    'surface': '#12151d',
    'surface-bright': '#1a1e2a',
    'surface-light': '#171b25',
    'surface-variant': '#1f2430',
    'on-surface': '#e6e8ee',
    'on-surface-variant': '#9aa1b0',
    'primary': '#60a5fa',
    'on-primary': '#0f172a',
    'primary-darken-1': '#3b82f6',
    'secondary': '#64748b',
    'secondary-darken-1': '#475569',
    'accent': '#93c5fd',
    'error': '#f87171',
    'info': '#60a5fa',
    'success': '#34d399',
    'warning': '#fbbf24',
    // 侧边栏：深色面板（深色模式）
    'sidebar-bg': '#0e1117',
    'sidebar-text': '#8b93a5',
    'sidebar-hover-text': '#e8ecf4',
    'header-bg': '#0e1117',
    'card-bg': '#171b25',
    // 代码区（CodeMirror / .code-block / 日志与 Prompt 代码框）：深色面板 + GitHub-dark 语法色
    'code-bg': '#161b22',
    'code-fg': '#cbd5e1',
    'code-property': '#79c0ff',
    'code-string': '#a5d6ff',
    'code-number': '#ffab70',
    'code-comment': '#8b949e',
  },
}

// 浅色主题
export const JuanNiangTheme: ThemeDefinition = {
  dark: false,
  colors: {
    'background': '#f5f6fa',
    'surface': '#ffffff',
    'surface-bright': '#ffffff',
    'surface-light': '#fbfcfe',
    'surface-variant': '#eceef5',
    'on-surface': '#1b2233',
    'on-surface-variant': '#5d6678',
    'primary': '#2563eb',
    'on-primary': '#ffffff',
    'primary-darken-1': '#1d4ed8',
    'secondary': '#64748b',
    'secondary-darken-1': '#475569',
    'accent': '#0369a1',
    'error': '#dc2626',
    'info': '#2563eb',
    'success': '#059669',
    'warning': '#d97706',
    // 侧边栏：白色面板（浅色模式，与 header/卡片同色系）
    'sidebar-bg': '#ffffff',
    'sidebar-text': '#475569',
    'sidebar-hover-text': '#1b2233',
    'header-bg': '#ffffff',
    'card-bg': '#ffffff',
    // 代码区：浅色面板 + GitHub-light 语法色（深浅切换时随 CSS 变量自动更新）
    'code-bg': '#f6f8fa',
    'code-fg': '#24292f',
    'code-property': '#0550ae',
    'code-string': '#0a3069',
    'code-number': '#116329',
    'code-comment': '#6e7781',
  },
}
