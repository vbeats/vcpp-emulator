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
</script>

<template>
  <div v-if="open" class="fixed inset-0 z-50 grid place-items-center bg-black/25 backdrop-blur-sm">
    <div class="panel glow w-[660px] max-h-[86vh] overflow-y-auto p-4 space-y-3">
      <div class="flex items-center justify-between gap-3">
        <div class="flex items-center gap-2">
          <span class="text-[14px] font-semibold">全天时段电价</span>
          <span class="text-[12px] text-mute font-mono">{{ pileNo }}</span>
        </div>
        <button
          class="shrink-0 w-6 h-6 flex items-center justify-center rounded-md text-[16px] leading-none text-mute hover:text-fg hover:bg-ink-850 transition"
          title="关闭"
          @click="emit('close')"
        >
          ×
        </button>
      </div>

      <div v-if="!billing" class="py-8 text-center text-[13px] text-mute">尚未收到平台下发的计费模型</div>

      <template v-else>
        <div class="flex flex-wrap items-center gap-3 text-[12px] text-mute">
          <span>模型编号 <b class="text-fg font-mono">0x{{ billing.modelNo.toString(16).toUpperCase().padStart(4, '0') }}</b></span>
          <span>计损比例 <b class="text-fg">{{ billing.lossRatio }}%</b></span>
          <span v-if="active">
            当前 <b class="text-accent">{{ active.start }}-{{ active.end }} {{ active.name }} ¥{{ price(active.price) }}/度</b>
          </span>
        </div>

        <div class="rounded-lg border border-line bg-ink-850 p-2.5 space-y-1.5">
          <div class="text-[12px] font-medium">费率段（电费 + 服务费 = 合计，元/度）</div>
          <div class="grid grid-cols-5 gap-2">
            <div v-for="s in sections" :key="s.index" class="rounded border border-line bg-white px-2 py-1.5 text-center">
              <div class="text-[12px] font-semibold">{{ s.name }}</div>
              <div class="text-[13px] font-mono text-accent">¥{{ price(s.price) }}</div>
              <div class="text-[10px] text-mute">电 {{ price(s.ep) }} + 服 {{ price(s.sp) }}</div>
            </div>
          </div>
        </div>

        <div class="space-y-1.5">
          <div class="text-[12px] font-medium">全天 48 个半小时时段价格（高亮为当前时段）</div>
          <div class="grid grid-cols-4 gap-1.5">
            <div
              v-for="s in slots"
              :key="s.index"
              class="rounded-lg border px-2 py-1.5"
              :class="s.index === currentSlot ? 'border-accent bg-accent/10' : 'border-line bg-white'"
            >
              <div class="flex items-center justify-between text-[11px]">
                <span class="font-mono text-mute">{{ s.start }}-{{ s.end }}</span>
                <span class="font-medium" :class="s.index === currentSlot ? 'text-accent' : 'text-fg-soft'">{{ s.name }}</span>
              </div>
              <div class="text-[13px] font-mono font-semibold" :class="s.index === currentSlot ? 'text-accent' : 'text-fg'">
                ¥{{ price(s.price) }}<span class="text-[10px] font-normal text-mute">/度</span>
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>
