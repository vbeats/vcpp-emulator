import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import type { BillingSlotView, BillingView, PileView } from './types'

// 当前半小时时段索引（0~47），每秒刷新一次以准确跨时段
export const useCurrentSlot = () => {
  const now = ref(new Date())
  let timer: ReturnType<typeof setInterval> | undefined
  onMounted(() => {
    timer = setInterval(() => {
      now.value = new Date()
    }, 1000)
  })
  onBeforeUnmount(() => {
    if (timer) clearInterval(timer)
  })
  return computed(() => now.value.getHours() * 2 + Math.floor(now.value.getMinutes() / 30))
}

// 取桩当前时段价格（按本机时间从下发的 48 时段模型定位）
export const currentSlotOf = (billing: BillingView | null | undefined, index: number): BillingSlotView | null =>
  billing?.slots?.[index] ?? null

export const pileCurrentSlot = (pile: PileView | null | undefined, index: number): BillingSlotView | null =>
  pile ? currentSlotOf(pile.billingModel, index) : null

export const formatPrice = (n: number | undefined) => Number(n ?? 0).toFixed(4)
