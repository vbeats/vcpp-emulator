<script setup lang="ts">
import { computed } from 'vue'
import type { PileView } from '../types'
import { formatPrice, pileCurrentSlot, useCurrentSlot } from '../billing'

const props = defineProps<{
  active: string
  pile: PileView | null
}>()
const emit = defineEmits<{ (e: 'billing', pile: PileView): void }>()

const slotIndex = useCurrentSlot()
const currentSlot = computed(() => pileCurrentSlot(props.pile, slotIndex.value))

const STATUS: Record<string, string> = {
  offline: '未连接',
  connecting: '连接中',
  online: '在线',
  error: '异常',
}

const rows = computed(() => {
  const p = props.pile
  if (!p) return []
  return [
    { label: '桩号', value: p.pileNo },
    { label: '桩类型', value: p.pileType },
    { label: '额定功率', value: `${p.ratedPower} kW` },
    { label: '程序版本', value: p.programVer },
    { label: '协议版本', value: `${p.versionDesc || p.version} (${p.version})` },
    { label: '服务端', value: p.addr },
    { label: '电价模型', value: p.billingModel ? `0x${p.billingModel.modelNo.toString(16).toUpperCase().padStart(4, '0')}` : '—' },
    { label: '帧计数', value: `${p.sentFrames} ↑ / ${p.recvFrames} ↓` },
    { label: '连接时间', value: p.connectedAt || '—' },
  ]
})
</script>

<template>
  <div v-if="!pile" class="grid place-items-center h-full text-[12px] text-mute">未选择充电桩</div>

  <div v-else-if="active === 'device'" class="space-y-3">
    <div class="rounded-xl border border-line bg-ink-850 px-3 py-2.5">
      <div class="flex items-center justify-between">
        <span class="text-[12px] text-mute">设备编号</span>
        <span class="font-mono text-[14px] font-semibold">{{ pile.pileNo }}</span>
      </div>
      <div class="mt-1 flex items-center justify-between text-[12px]">
        <span class="text-mute">连接状态</span>
        <span :class="pile.status === 'online' ? 'text-accent' : 'text-mute'">{{ STATUS[pile.status] ?? pile.status }}</span>
      </div>
    </div>

    <div>
      <div class="mb-1 text-[11px] font-semibold text-mute tracking-wide">设备参数</div>
      <div class="rounded-xl border border-line overflow-hidden">
        <div
          v-for="r in rows"
          :key="r.label"
          class="flex items-center justify-between gap-3 px-3 py-2 border-t first:border-t-0 border-line/70 text-[12px]"
        >
          <span class="text-mute shrink-0">{{ r.label }}</span>
          <span class="font-mono truncate text-right" :title="String(r.value)">{{ r.value }}</span>
        </div>
      </div>
    </div>
  </div>

  <div v-else-if="active === 'runtime'" class="space-y-3">
    <div class="rounded-xl border border-line bg-ink-850 p-3 space-y-2">
      <div class="text-[11px] font-semibold text-mute tracking-wide">当前时段电价</div>
      <button
        v-if="currentSlot"
        class="w-full rounded-lg border border-accent/40 bg-accent/10 px-3 py-2.5 flex items-center justify-between text-left hover:bg-accent/15 transition"
        title="点击查看全天时段电价"
        @click="emit('billing', pile)"
      >
        <div>
          <div class="text-[12px] text-accent">{{ currentSlot.name }} · {{ currentSlot.start }}-{{ currentSlot.end }}</div>
          <div class="mt-0.5 text-[11px] text-mute">点击查看全天 48 时段价格</div>
        </div>
        <div class="font-mono text-[18px] font-semibold text-accent">¥{{ formatPrice(currentSlot.price) }}<span class="text-[11px] font-normal text-mute">/度</span></div>
      </button>
      <div v-else class="text-[12px] text-mute">尚未下发计费模型</div>
    </div>

    <div>
      <div class="mb-1 text-[11px] font-semibold text-mute tracking-wide">运行统计</div>
      <div class="rounded-xl border border-line overflow-hidden">
        <div class="flex items-center justify-between px-3 py-2 border-b border-line/70 text-[12px]">
          <span class="text-mute">状态</span>
          <span :class="pile.status === 'online' ? 'text-accent' : 'text-mute'">{{ STATUS[pile.status] ?? pile.status }}</span>
        </div>
        <div class="flex items-center justify-between px-3 py-2 border-b border-line/70 text-[12px]">
          <span class="text-mute">连接时间</span>
          <span class="font-mono truncate">{{ pile.connectedAt || '—' }}</span>
        </div>
        <div class="flex items-center justify-between px-3 py-2 text-[12px]">
          <span class="text-mute">收发帧</span>
          <span class="font-mono">{{ pile.sentFrames }} ↑ / {{ pile.recvFrames }} ↓</span>
        </div>
      </div>
    </div>

    <div v-if="pile.lastError" class="rounded-lg border border-rose-400/40 bg-rose-400/10 px-3 py-2 text-[12px] text-rose-600">
      {{ pile.lastError }}
    </div>
  </div>

  <div v-else class="grid place-items-center h-full text-[12px] text-mute">点击左侧按钮展示内容</div>
</template>
