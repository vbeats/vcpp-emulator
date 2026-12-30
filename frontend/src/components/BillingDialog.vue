<script setup lang="ts">
import { computed } from 'vue'
import type { BillingView } from '../types'

const props = defineProps<{
  open: boolean
  pileNo: string
  billing: BillingView | null
  currentSlot: number
}>()
const emit = defineEmits<{ (e: 'close'): void }>()

const sections = computed(() => props.billing?.sections ?? [])
const slots = computed(() => props.billing?.slots ?? [])
const active = computed(() => slots.value[props.currentSlot] ?? null)
const price = (n: number | undefined) => Number(n ?? 0).toFixed(4)
const pad = (n: number) => String(n).padStart(2, '0')

// 按小时聚合 48 个半小时时段，每小时一张卡片，避免信息过密
const hours = computed(() =>
  Array.from({ length: 24 }, (_, hour) => ({
    hour,
    range: `${pad(hour)}:00 - ${pad((hour + 1) % 24)}:00`,
    slots: [slots.value[hour * 2], slots.value[hour * 2 + 1]].filter((s) => s != null),
  })),
)

// 费率段配色：卡片、色点与时段色条保持一致
const STYLES: Record<string, { dot: string; text: string; soft: string; bar: string }> = {
  尖: { dot: 'bg-rose-500', text: 'text-rose-600', soft: 'border-rose-200 bg-rose-50/70', bar: 'border-rose-400' },
  峰: { dot: 'bg-orange-500', text: 'text-orange-600', soft: 'border-orange-200 bg-orange-50/70', bar: 'border-orange-400' },
  平: { dot: 'bg-accent-2', text: 'text-accent-2', soft: 'border-blue-200 bg-blue-50/70', bar: 'border-accent-2' },
  谷: { dot: 'bg-accent', text: 'text-accent', soft: 'border-emerald-200 bg-emerald-50/70', bar: 'border-accent' },
  深谷: { dot: 'bg-cyan-500', text: 'text-cyan-600', soft: 'border-cyan-200 bg-cyan-50/70', bar: 'border-cyan-400' },
}
const styleOf = (name: string) => STYLES[name] ?? STYLES['平']
</script>

<template>
  <div v-if="open" class="fixed inset-0 z-50 grid place-items-center bg-black/25 backdrop-blur-sm p-4">
    <div class="panel glow w-[880px] max-w-full max-h-[88vh] overflow-y-auto p-5 space-y-4">
      <div class="flex items-center justify-between gap-3 pb-3 border-b border-line">
        <div class="flex items-center gap-2.5">
          <span class="w-1 h-4 rounded-full bg-accent"></span>
          <span class="text-[15px] font-semibold">全天时段电价</span>
          <span class="text-[12px] text-mute font-mono px-2 py-0.5 rounded-md border border-line bg-ink-850">{{ pileNo }}</span>
        </div>
        <button
          class="shrink-0 w-7 h-7 flex items-center justify-center rounded-md text-[16px] leading-none text-mute hover:text-fg hover:bg-ink-850 transition"
          title="关闭"
          @click="emit('close')"
        >
          ×
        </button>
      </div>

      <div v-if="!billing" class="py-10 text-center text-[13px] text-mute">尚未收到平台下发的计费模型</div>

      <template v-else>
        <div class="grid grid-cols-3 gap-3">
          <div class="rounded-lg border border-line bg-ink-850 px-3.5 py-2.5">
            <div class="text-[11px] text-mute">计费模型编号</div>
            <div class="mt-0.5 text-[14px] font-mono font-semibold">0x{{ billing.modelNo.toString(16).toUpperCase().padStart(4, '0') }}</div>
          </div>
          <div class="rounded-lg border border-line bg-ink-850 px-3.5 py-2.5">
            <div class="text-[11px] text-mute">计损比例</div>
            <div class="mt-0.5 text-[14px] font-mono font-semibold">{{ billing.lossRatio }}%</div>
          </div>
          <div v-if="active" class="rounded-lg border border-accent/30 bg-accent/5 px-3.5 py-2.5">
            <div class="text-[11px] text-mute">当前 · {{ active.start }}-{{ active.end }} {{ active.name }}</div>
            <div class="mt-0.5 text-[14px] font-mono font-semibold text-accent">
              ¥{{ price(active.price) }}<span class="ml-0.5 text-[11px] font-normal text-mute">/度</span>
            </div>
          </div>
        </div>

        <div class="rounded-lg border border-line bg-ink-850 p-3.5 space-y-2.5">
          <div class="flex items-center justify-between gap-2">
            <div class="text-[13px] font-medium">费率段</div>
            <div class="text-[11px] text-mute">电费 + 服务费 = 合计（元/度）</div>
          </div>
          <div class="grid grid-cols-5 gap-2.5">
            <div
              v-for="s in sections"
              :key="s.index"
              class="rounded-lg border bg-white px-3 py-2.5 space-y-1"
              :class="styleOf(s.name).soft"
            >
              <div class="flex items-center gap-1.5">
                <span class="w-2 h-2 rounded-full shrink-0" :class="styleOf(s.name).dot"></span>
                <span class="text-[12px] font-semibold" :class="styleOf(s.name).text">{{ s.name }}</span>
              </div>
              <div class="text-[16px] font-mono font-semibold" :class="styleOf(s.name).text">¥{{ price(s.price) }}</div>
              <div class="text-[10px] text-mute">电费 {{ price(s.ep) }} · 服务费 {{ price(s.sp) }}</div>
            </div>
          </div>
        </div>

        <div class="space-y-2.5">
          <div class="flex items-center justify-between gap-2">
            <div class="text-[13px] font-medium">全天 48 个半小时时段价格</div>
            <div class="flex items-center gap-1.5 text-[11px] text-mute">
              <span class="inline-block w-2.5 h-2.5 rounded-sm border border-accent bg-accent/15"></span>
              当前时段高亮 · 左侧色条对应费率段
            </div>
          </div>
          <div class="grid grid-cols-6 gap-2.5">
            <div v-for="h in hours" :key="h.hour" class="rounded-lg border border-line bg-white p-2.5 space-y-1.5">
              <div class="font-mono text-[11px] font-medium text-fg-soft">{{ h.range }}</div>
              <div
                v-for="s in h.slots"
                :key="s.index"
                class="flex items-center gap-2 rounded-md border-l-2 bg-ink-850 px-2 py-1 transition"
                :class="[styleOf(s.name).bar, s.index === currentSlot ? 'bg-accent/10 ring-1 ring-accent/40' : '']"
                :title="`${s.start}-${s.end} ${s.name} ¥${price(s.price)}/度`"
              >
                <span class="font-mono text-[10px] text-mute">{{ s.start }}</span>
                <span
                  class="ml-auto font-mono text-[12px] font-semibold"
                  :class="s.index === currentSlot ? 'text-accent' : 'text-fg'"
                >¥{{ price(s.price) }}</span>
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>
