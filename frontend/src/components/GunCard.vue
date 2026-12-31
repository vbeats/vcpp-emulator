<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import QRCode from 'qrcode'
import type { GunView } from '../types'

const props = defineProps<{ gun: GunView; offline?: boolean }>()
const emit = defineEmits<{
  (e: 'start', gun: number): void
  (e: 'stop', gun: number): void
  (e: 'plug', gun: number, plugged: boolean): void
  (e: 'fault', gun: number, fault: boolean): void
}>()

const STATUS: Record<string, { text: string; cls: string }> = {
  idle: { text: '空闲', cls: 'text-mute border-line' },
  plugged: { text: '已插枪', cls: 'text-accent-2 border-accent-2/40 bg-accent-2/10' },
  starting: { text: '启动中', cls: 'text-amber-600 border-amber-400/50 bg-amber-400/10' },
  charging: { text: '充电中', cls: 'text-accent border-accent/40 bg-accent/10' },
  stopping: { text: '停止中', cls: 'text-amber-600 border-amber-400/50 bg-amber-400/10' },
  fault: { text: '故障', cls: 'text-rose-600 border-rose-400/40 bg-rose-400/10' },
}

const TARGET_TEXT: Record<string, string> = {
  amount: '金额',
  time: '时长',
  energy: '电量',
  soc: 'SOC',
}

const st = computed(() => STATUS[props.gun.status] ?? { text: props.gun.status || '未知', cls: 'text-mute border-line' })
const busy = computed(() => props.gun.status === 'charging' || props.gun.status === 'starting' || props.gun.status === 'stopping')
const progress = computed(() => Math.round(Math.min(1, Math.max(0, props.gun.progress)) * 100))
const targetValue = computed(() => {
  const t = props.gun.target
  if (!t) return ''
  switch (t.mode) {
    case 'amount':
      return `${t.amount.toFixed(2)} 元`
    case 'time':
      return `${t.minute.toFixed(0)} 分钟`
    case 'energy':
      return `${t.energy.toFixed(2)} kWh`
    case 'soc':
      return `${t.soc}%`
    default:
      return '—'
  }
})

// 状态附加信息：仅展示停止原因 / 等待确认等过程态，流水号、卡号、VIN 等在下方详情逐项展示
const statusInfo = computed(() => {
  if (props.gun.stopReason) return { text: `停止原因：${props.gun.stopReason}`, cls: 'text-amber-600' }
  if (props.gun.waitSeconds > 0) return { text: `等待平台确认 ${props.gun.waitSeconds}s`, cls: 'text-fg-soft' }
  return { text: '—', cls: 'text-fg-soft' }
})

const num = (v: number, d = 1) => (Number.isFinite(v) ? v.toFixed(d) : '0.' + '0'.repeat(d))

// 二维码：按枪号渲染，内容为前缀 + 2 位枪号（由后端拼接）。生成 PNG 数据 URL 供 <img> 展示。
const qrUrl = ref('')
watch(
  () => props.gun.qrCode,
  async (code) => {
    if (!code) {
      qrUrl.value = ''
      return
    }
    try {
      qrUrl.value = await QRCode.toDataURL(code, { width: 220, margin: 1, errorCorrectionLevel: 'M' })
    } catch {
      qrUrl.value = ''
    }
  },
  { immediate: true },
)
</script>

<template>
  <!-- 各区块固定顺序与高度，空闲/充电状态切换时只更新内容，不移动位置 -->
  <div class="panel p-5 flex flex-col gap-3.5 transition-colors" :class="busy ? 'glow' : ''">
    <!-- 枪头信息 -->
    <div class="flex items-center justify-between gap-3 min-h-[36px]">
      <div class="flex items-center gap-2 min-w-0">
        <span class="text-[15px] font-semibold tracking-wide">枪 {{ gun.no }}</span>
        <span class="px-2.5 py-0.5 rounded-full border text-[12px] leading-tight" :class="st.cls">{{ st.text }}</span>
      </div>
      <div class="flex items-center gap-2 shrink-0">
        <button
          class="px-2.5 py-2 rounded-md border border-line text-[12px] text-mute hover:text-fg hover:border-accent-2/60 transition"
          :title="gun.plugged ? '拔枪' : '插枪'"
          @click="emit('plug', gun.no, !gun.plugged)"
        >
          {{ gun.plugged ? '拔枪' : '插枪' }}
        </button>
        <button
          class="px-2.5 py-2 rounded-md border text-[12px] transition"
          :class="gun.status === 'fault' ? 'border-rose-400/40 text-rose-600 hover:bg-rose-400/10' : 'border-line text-mute hover:text-fg'"
          :title="gun.status === 'fault' ? '清除故障' : '置故障'"
          @click="emit('fault', gun.no, gun.status !== 'fault')"
        >
          {{ gun.status === 'fault' ? '清除故障' : '故障' }}
        </button>
        <button
          v-if="busy"
          class="px-3 py-2 rounded-md border border-rose-400/40 text-[12px] text-rose-600 hover:bg-rose-400/10 transition"
          @click="emit('stop', gun.no)"
        >
          停止
        </button>
        <button
          v-else
          class="px-3 py-2 rounded-md border border-accent/40 text-[12px] text-accent hover:bg-accent/10 transition disabled:opacity-40"
          :disabled="offline || gun.status === 'fault'"
          @click="emit('start', gun.no)"
        >
          启动充电
        </button>
      </div>
    </div>

    <!-- SOC -->
    <div class="flex items-end gap-4 h-[64px]">
      <div class="font-mono text-[34px] leading-none text-fg">{{ gun.soc }}<span class="text-[15px] text-mute ml-0.5">%</span></div>
      <div class="flex-1 pb-0.5">
        <div class="h-2.5 rounded-full bg-ink-700 overflow-hidden">
          <div
            class="h-full rounded-full transition-[width] duration-500"
            :class="busy ? 'bg-accent' : 'bg-accent-2'"
            :style="{ width: (busy ? progress : gun.soc) + '%' }"
          />
        </div>
        <div class="mt-3 flex justify-between text-[12px] text-mute">
          <span>{{ busy ? `目标进度 ${progress}%` : '电池 SOC' }}</span>
          <span>{{ targetValue ? `目标${TARGET_TEXT[gun.target?.mode ?? ''] ?? ''} ${targetValue}` : '—' }}</span>
        </div>
      </div>
    </div>

    <!-- 充电二维码：始终占位，保证状态切换时区块尺寸不变 -->
    <div class="flex items-center gap-4 rounded-xl border border-accent/25 bg-ink-850 p-3 h-[156px]">
      <div class="shrink-0 rounded-md bg-white p-1.5 ring-1 ring-line w-[132px] h-[132px] flex items-center justify-center">
        <img v-if="qrUrl" :src="qrUrl" class="block h-[120px] w-[120px]" alt="充电二维码" />
        <span v-else class="text-[11px] text-mute">暂无二维码</span>
      </div>
      <div class="min-w-0 flex-1">
        <div class="mb-1.5 text-[12px] font-medium text-mute">充电二维码 · 枪 {{ gun.no }}</div>
        <div v-if="gun.qrCode" class="break-all text-[12px] leading-snug text-fg-soft" :title="gun.qrCode">{{ gun.qrCode }}</div>
        <div v-else class="text-[12px] text-mute">等待平台下发二维码</div>
      </div>
    </div>

    <!-- 实时参数：固定两行三列 -->
    <div class="grid grid-cols-3 gap-3">
      <div class="rounded-lg bg-ink-850 border border-line/60 px-3.5 py-2.5 h-[72px] space-y-1">
        <div class="text-[12px] text-mute">电压</div>
        <div class="font-mono text-[16px]">{{ num(gun.voltage) }}<span class="text-[11px] text-mute ml-0.5">V</span></div>
      </div>
      <div class="rounded-lg bg-ink-850 border border-line/60 px-3.5 py-2.5 h-[72px] space-y-1">
        <div class="text-[12px] text-mute">电流</div>
        <div class="font-mono text-[16px]">{{ num(gun.current) }}<span class="text-[11px] text-mute ml-0.5">A</span></div>
      </div>
      <div class="rounded-lg bg-ink-850 border border-line/60 px-3.5 py-2.5 h-[72px] space-y-1">
        <div class="text-[12px] text-mute">功率</div>
        <div class="font-mono text-[16px]">{{ num(gun.power) }}<span class="text-[11px] text-mute ml-0.5">kW</span></div>
      </div>
      <div class="rounded-lg bg-ink-850 border border-line/60 px-3.5 py-2.5 h-[72px] space-y-1">
        <div class="text-[12px] text-mute">已充电量</div>
        <div class="font-mono text-[16px]">{{ num(gun.energy, 3) }}<span class="text-[11px] text-mute ml-0.5">kWh</span></div>
      </div>
      <div class="rounded-lg bg-ink-850 border border-line/60 px-3.5 py-2.5 h-[72px] space-y-1">
        <div class="text-[12px] text-mute">金额</div>
        <div class="font-mono text-[16px]">{{ num(gun.amount, 2) }}<span class="text-[11px] text-mute ml-0.5">元</span></div>
      </div>
      <div class="rounded-lg bg-ink-850 border border-line/60 px-3.5 py-2.5 h-[72px] space-y-1">
        <div class="text-[12px] text-mute">时长 / 剩余</div>
        <div class="font-mono text-[16px]">{{ gun.minutes }}<span class="text-[11px] text-mute mx-0.5">/</span>{{ gun.remainMinutes }}<span class="text-[11px] text-mute ml-0.5">min</span></div>
      </div>
    </div>

    <!-- 会话详情与环境量：固定高度占位，充电中可查看流水号、卡号、VIN 等 -->
    <div class="rounded-lg border border-line/60 bg-ink-850/60 px-3.5 py-2.5 min-h-[158px] flex flex-col justify-between gap-1 text-[12px]">
      <div class="flex items-center justify-between gap-2">
        <span class="text-mute shrink-0">枪温 / 电池温</span>
        <span class="font-mono">{{ gun.gunTemp }}℃ / {{ gun.batteryTemp }}℃</span>
      </div>
      <div class="flex items-center justify-between gap-2">
        <span class="text-mute shrink-0">BMS 需求</span>
        <span class="font-mono">{{ num(gun.maxVolts) }}V / {{ num(gun.maxAmps) }}A</span>
      </div>
      <div class="flex items-center justify-between gap-2">
        <span class="text-mute shrink-0">启动方式</span>
        <span class="font-mono truncate" :title="gun.startType">{{ gun.startType || '—' }}</span>
      </div>
      <div class="flex items-center justify-between gap-2">
        <span class="text-mute shrink-0">卡号 / VIN</span>
        <span class="font-mono truncate" :title="`${gun.cardNo || '—'} / ${gun.vin || '—'}`">
          {{ gun.cardNo || '—' }} / {{ gun.vin || '—' }}
        </span>
      </div>
      <div class="flex items-center justify-between gap-2">
        <span class="text-mute shrink-0">交易流水号</span>
        <span class="font-mono truncate" :title="gun.tradeNo">{{ gun.tradeNo || '—' }}</span>
      </div>
      <div class="flex items-center justify-between gap-2">
        <span class="text-mute shrink-0">状态信息</span>
        <span class="font-mono truncate" :class="statusInfo.cls" :title="statusInfo.text">{{ statusInfo.text }}</span>
      </div>
    </div>
  </div>
</template>
