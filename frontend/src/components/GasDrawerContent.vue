<script setup lang="ts">
import { computed, ref } from 'vue'
import type { DispenserView, FuelOrder, PushMessage } from '../types'

const props = defineProps<{
  active: string
  dispenser: DispenserView | null
  orders: FuelOrder[]
  pushes: PushMessage[]
}>()

const SHOW_PUSH = 20
const SHOW_ORDER = 8
const expanded = ref<string[]>([])

const recentOrders = computed(() => (props.orders ?? []).slice(0, SHOW_ORDER))
const recentPushes = computed(() => (props.pushes ?? []).slice(-SHOW_PUSH).slice().reverse())

const num = (v: number | null | undefined, d = 2) =>
  Number.isFinite(v as number) ? (v as number).toFixed(d) : (0).toFixed(d)

const channelText = (c: string) =>
  c === 'rabbitmq' ? 'RabbitMQ' : c === 'http' ? 'HTTP' : '未启用'

const kindText = (k: string) => (k === 'order' ? '加油订单' : '加油进度')

const toggle = (id: string) => {
  const i = expanded.value.indexOf(id)
  if (i >= 0) expanded.value.splice(i, 1)
  else expanded.value.push(id)
}
</script>

<template>
  <div v-if="!dispenser" class="grid place-items-center h-full text-[12px] text-mute">未选择加油机</div>

  <div v-else-if="active === 'device'" class="space-y-3">
    <div class="rounded-xl border border-line bg-ink-850 px-3 py-2.5">
      <div class="flex items-center justify-between">
        <span class="text-[12px] text-mute">加油机编号</span>
        <span class="font-mono text-[14px] font-semibold">{{ dispenser.dispenserNo }}</span>
      </div>
      <div class="mt-1 flex items-center justify-between text-[12px]">
        <span class="text-mute">状态</span>
        <span>{{ dispenser.statusText || dispenser.status }}</span>
      </div>
    </div>

    <div>
      <div class="mb-1 text-[11px] font-semibold text-mute tracking-wide">油枪与油品</div>
      <div class="rounded-xl border border-line overflow-hidden">
        <div
          v-for="n in dispenser.nozzles ?? []"
          :key="n.no"
          class="flex items-center justify-between gap-2 px-3 py-2 border-t first:border-t-0 border-line/70 text-[12px]"
        >
          <span class="text-mute">{{ n.no }} 号枪</span>
          <span class="flex items-center gap-1.5 font-mono" :style="{ color: n.fuelColor || undefined }">
            <span class="w-1.5 h-3.5 rounded-full shrink-0" :style="{ background: n.fuelColor || '#6f7b93' }" />
            {{ n.fuelCode }} · {{ n.fuelName }}
          </span>
        </div>
      </div>
    </div>

    <div class="rounded-xl border border-line overflow-hidden">
      <div class="flex items-center justify-between px-3 py-2 text-[12px]">
        <span class="text-mute">油枪总数</span>
        <span class="font-mono">{{ dispenser.nozzleCount }}</span>
      </div>
    </div>
  </div>

  <div v-else-if="active === 'orders'" class="space-y-2">
    <div class="flex items-center gap-2">
      <span class="text-[12px] font-semibold">最近加油订单</span>
      <span class="text-[11px] text-mute">{{ recentOrders.length }} 条</span>
    </div>
    <div v-if="!recentOrders.length" class="rounded-xl border border-line border-dashed px-3 py-8 text-center text-[12px] text-mute">
      暂无订单，发起加油并完成挂枪后在此展示
    </div>
    <div v-else class="space-y-1.5">
      <div
        v-for="o in recentOrders"
        :key="o.orderNo"
        class="rounded-lg border border-line bg-ink-850 px-2.5 py-2 text-[12px] space-y-1"
      >
        <div class="flex items-center justify-between gap-2">
          <span class="font-mono truncate">{{ o.orderNo }}</span>
          <span class="text-mute shrink-0">{{ o.dispenserNo }} / {{ o.nozzleNo }} 枪</span>
        </div>
        <div class="flex items-center justify-between gap-2 text-mute">
          <span :style="{ color: o.fuelColor || undefined }">{{ o.fuelCode }}</span>
          <span class="font-mono">{{ num(o.volume, 4) }} L · {{ num(o.amount) }} 元 · {{ num(o.price) }} 元/L</span>
        </div>
        <div class="flex items-center justify-between gap-2 font-mono text-[11px] text-mute">
          <span>泵码 {{ num(o.pumpStart, 4) }} → {{ num(o.pumpEnd, 4) }}</span>
          <span>{{ o.stopReason || '—' }}</span>
        </div>
      </div>
    </div>
  </div>

  <div v-else-if="active === 'pushes'" class="space-y-2">
    <div class="flex items-center gap-2">
      <span class="text-[12px] font-semibold">数据推送记录</span>
      <span class="text-[11px] text-mute">最近 {{ recentPushes.length }} 条</span>
    </div>
    <div v-if="!recentPushes.length" class="rounded-xl border border-line border-dashed px-3 py-8 text-center text-[12px] text-mute">
      暂无推送记录
    </div>
    <div v-else class="space-y-1">
      <div
        v-for="p in recentPushes"
        :key="p.id"
        class="rounded-lg border border-line bg-ink-850 px-2.5 py-1.5 cursor-pointer hover:border-accent-2/40"
        @click="toggle(String(p.id))"
      >
        <div class="flex items-center gap-2 text-[12px]">
          <span class="text-mute font-mono">{{ p.time }}</span>
          <span class="px-1 rounded border border-line text-[11px] text-accent-2">{{ channelText(p.channel) }}</span>
          <span class="px-1 rounded border border-line text-[11px] text-mute">{{ kindText(p.kind) }}</span>
          <span class="font-mono text-mute truncate flex-1">{{ p.target }}</span>
        </div>
        <pre
          v-if="expanded.includes(String(p.id))"
          class="mt-1 px-2 py-1.5 rounded bg-white border border-line/60 whitespace-pre-wrap break-all text-[11px] text-mute"
        >{{ p.payload }}</pre>
      </div>
    </div>
  </div>

  <div v-else class="grid place-items-center h-full text-[12px] text-mute">点击右侧按钮展示内容</div>
</template>
