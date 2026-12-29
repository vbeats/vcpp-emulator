<script setup lang="ts">
import { computed } from 'vue'
import NozzleCard from './NozzleCard.vue'
import type { DispenserView, FuelOption } from '../types'

const props = defineProps<{
  dispenser: DispenserView | null
  fuels: FuelOption[]
}>()
const emit = defineEmits<{
  (e: 'edit', d: DispenserView): void
  (e: 'start', nozzleNo: string): void
  (e: 'stop', nozzleNo: string): void
  (e: 'lift', nozzleNo: string, lifted: boolean): void
  (e: 'fuel', nozzleNo: string, code: string): void
}>()

const STATUS: Record<string, string> = {
  offline: 'text-mute border-line',
  idle: 'text-accent border-accent/40 bg-accent/10',
  fueling: 'text-accent border-accent/40 bg-accent/10',
  fault: 'text-rose-600 border-rose-400/40 bg-rose-400/10',
}

const st = computed(() => STATUS[props.dispenser?.status ?? ''] ?? 'text-mute border-line')
</script>

<template>
  <section class="panel flex flex-col h-full min-h-0">
    <header v-if="dispenser" class="flex items-center gap-2.5 px-4 py-2.5 border-b border-line">
      <span class="font-mono text-[15px] font-semibold">{{ dispenser.dispenserNo }}</span>
      <span class="px-2 py-0.5 rounded-full border text-[11px]" :class="st">
        {{ dispenser.statusText || dispenser.status }}
      </span>
      <span class="text-[12px] text-mute">{{ dispenser.nozzleCount }} 把油枪</span>
      <div class="flex-1" />
      <button class="px-2.5 py-1 rounded-md border border-line text-[12px] hover:text-fg transition" @click="emit('edit', dispenser)">
        编辑
      </button>
    </header>

    <div v-if="!dispenser" class="flex-1 grid place-items-center text-[13px] text-mute">
      选择左侧加油机查看实时数据
    </div>

    <div v-else class="flex-1 min-h-0 overflow-y-auto px-3 py-4">
      <div class="w-full min-h-full flex flex-col justify-center">
        <div class="grid gap-6 grid-cols-[repeat(auto-fit,minmax(380px,1fr))]">
          <NozzleCard
            v-for="n in dispenser.nozzles ?? []"
            :key="n.no"
            :nozzle="n"
            :fuels="fuels"
            @start="emit('start', $event)"
            @stop="emit('stop', $event)"
            @lift="(no, lifted) => emit('lift', no, lifted)"
            @fuel="(no, code) => emit('fuel', no, code)"
          />
        </div>
      </div>
    </div>
  </section>
</template>
