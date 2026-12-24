import { nextTick, onBeforeUnmount, toValue, watch, type MaybeRefOrGetter } from 'vue'

/** 对通过表格按钮或菜单打开的弹窗，在关闭后恢复触发控件焦点。 */
export function useDialogFocus(open: MaybeRefOrGetter<boolean>) {
  let trigger: HTMLElement | null = null
  let active = true
  onBeforeUnmount(() => { active = false })
  watch(() => toValue(open), async (value) => {
    if (value) {
      trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null
      return
    }
    await nextTick()
    if (active && !toValue(open) && trigger?.isConnected && !trigger.matches(':disabled')) trigger.focus({ preventScroll: true })
  })
}
