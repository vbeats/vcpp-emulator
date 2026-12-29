<script setup lang="ts">
import { computed } from 'vue'
import GunCard from './GunCard.vue'
import type { GunView, PileView } from '../types'
import { formatPrice, pileCurrentSlot, useCurrentSlot } from '../billing'

const props = defineProps<{ pile: PileView | null }>()
const emit = defineEmits<{
  (e: 'edit', pile: PileView): void
  (e: 'toggle', pile: PileView): void
  (e: 'start', gun: number): void
  (e: 'stop', gun: number): void
  (e: 'plug', gun: number, plugged: boolean): void
  (e: 'fault', gun: number, fault: boolean): void
  (e: 'billing', pile: PileView): void
}>()

const offline = computed(() => !props.pile || props.pile.status !== 'online')
const slotIndex = useCurrentSlot()
const currentSlot = computed(() => pileCurrentSlot(props.pile, slotIndex.value))

const STATUS: Record<string, string> = {
  offline: '未连接',
  connecting: '连接中',
  online: '在线',
  error: '异常',
}

</script>

<template>
  <section class="panel flex flex-col h-full min-h-0">
    <header v-if="pile" class="flex items-center gap-2.5 px-4 py-2.5 border-b border-line">
      <span class="font-mono text-[15px] font-semibold">{{ pile.pileNo }}</span>
      <span
        class="px-2 py-0.5 rounded-full border text-[11px]"
        :class="pile.status === 'online' ? 'text-accent border-accent/40 bg-accent/10' : 'text-mute border-line'"
      >
        {{ STATUS[pile.status] ?? pile.status }}
      </span>
      <span class="text-[12px] text-mute">{{ pile.versionDesc }} · {{ pile.gunCount }} 枪</span>
      <button
        v-if="currentSlot"
        class="px-2.5 py-1 rounded-md border border-accent/40 bg-accent/10 text-[12px] text-accent hover:bg-accent/20 transition flex items-center gap-1.5"
        title="点击查看全天时段电价"
        @click="emit('billing', pile)"
      >
        <span>{{ currentSlot.name }}</span>
        <span class="font-mono font-semibold">¥{{ formatPrice(currentSlot.price) }}/度</span>
        <span class="text-[11px] text-mute">{{ currentSlot.start }}-{{ currentSlot.end }}</span>
      </button>
      <div class="flex-1" />
      <button class="px-2.5 py-1 rounded-md border border-line text-[12px] hover:text-fg transition" @click="emit('edit', pile)">
        编辑
      </button>
      <button
        class="px-2.5 py-1 rounded-md border text-[12px] transition"
        :class="pile.status === 'offline' ? 'border-accent/40 text-accent hover:bg-accent/10' : 'border-line text-mute hover:text-fg'"
        @click="emit('toggle', pile)"
      >
        {{ pile.status === 'offline' ? '启动连接' : '断开连接' }}
      </button>
    </header>

    <div v-if="!pile" class="flex-1 grid place-items-center text-[13px] text-mute">选择左侧充电桩查看实时数据</div>

    <div v-else class="flex-1 min-h-0 overflow-y-auto px-3 py-4">
      <div class="w-full min-h-full flex flex-col justify-center gap-6">
        <div v-if="pile.lastError" class="rounded-lg border border-rose-400/40 bg-rose-400/10 px-3.5 py-2.5 text-[12px] text-rose-600">
          {{ pile.lastError }}
        </div>

        <div class="grid gap-6 grid-cols-[repeat(auto-fit,minmax(380px,1fr))]">
          <GunCard
            v-for="g in pile.guns ?? []"
            :key="g.no"
            :gun="g as GunView"
            :offline="offline"
            @start="emit('start', $event)"
            @stop="emit('stop', $event)"
            @plug="(no, plugged) => emit('plug', no, plugged)"
            @fault="(no, fault) => emit('fault', no, fault)"
          />
        </div>
      </div>
    </div>
  </section>
</template>
