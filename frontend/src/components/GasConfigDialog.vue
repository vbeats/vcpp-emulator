<script setup lang="ts">
import { ref, watch } from 'vue'
import type { FuelOption, GasConfig } from '../types'

const props = defineProps<{ open: boolean; gas: GasConfig | null; fuels: FuelOption[] }>()
const emit = defineEmits<{
  (e: 'submit', gas: GasConfig): void
  (e: 'close'): void
}>()

const DEFAULTS: GasConfig = {
  pushMode: 'rabbitmq',
  rabbitmq: {
    host: '10.88.0.81',
    port: 5672,
    username: 'guest',
    password: 'guest',
    vhost: '/',
    exchange: 'vcpp.gas',
    routingKeyProgress: 'vcpp.gas.{dispenser}.{nozzle}.progress',
    routingKeyOrder: 'vcpp.gas.{dispenser}.{nozzle}.order',
  },
  http: {
    baseUrl: 'http://10.88.0.81:18083',
    pathProgress: '/api/gas/fuel/progress',
    pathOrder: '/api/gas/fuel/order',
    token: '',
    timeoutSec: 10,
  },
  prices: [],
  dispensers: [],
  pushIntervalSec: 5,
  tankVolumeL: 60,
  lastStartFuel: { target: { mode: 'amount', amount: 200, volume: 30 }, cardNo: '88888888', plateNo: '京A12345' },
}

const form = ref<GasConfig>({ ...DEFAULTS })

const PUSH_MODES = [
  { value: 'none', label: '不推送' },
  { value: 'rabbitmq', label: 'RabbitMQ' },
  { value: 'http', label: 'HTTP' },
]

// 每次打开表单按当前持久化配置回填
watch(
  () => [props.open, props.gas] as const,
  ([open, gas]) => {
    if (!open) return
    const base = gas ?? DEFAULTS
    const saved = new Map((base.prices ?? []).map((p) => [p.code, p.price]))
    form.value = {
      ...DEFAULTS,
      ...base,
      rabbitmq: { ...DEFAULTS.rabbitmq, ...(base.rabbitmq ?? {}) },
      http: { ...DEFAULTS.http, ...(base.http ?? {}) },
      prices: props.fuels.map((f) => ({ code: f.code, price: saved.get(f.code) ?? 0 })),
      dispensers: (base.dispensers ?? []).map((d) => ({ ...d, nozzles: (d.nozzles ?? []).map((n) => ({ ...n })) })),
      lastStartFuel: { ...DEFAULTS.lastStartFuel, ...(base.lastStartFuel ?? {}) },
    }
  },
  { immediate: true },
)

const priceOf = (code: string) => (form.value.prices ?? []).find((p) => p.code === code)?.price ?? 0

const setPrice = (code: string, v: string) => {
  const p = (form.value.prices ?? []).find((it) => it.code === code)
  if (p) p.price = Number(v) || 0
}
</script>

<template>
  <div v-if="open" class="fixed inset-0 z-50 grid place-items-center bg-black/25 backdrop-blur-sm">
    <div class="panel glow w-[620px] max-h-[86vh] overflow-y-auto p-4 space-y-4">
      <div class="flex items-center justify-between gap-3">
        <div class="text-[14px] font-semibold">数据推送配置（全站公共）</div>
        <button class="shrink-0 w-6 h-6 flex items-center justify-center rounded-md text-[16px] leading-none text-mute hover:text-fg hover:bg-ink-850 transition" title="关闭" @click="emit('close')">×</button>
      </div>
      <div class="-mt-2 text-[11px] text-mute">推送通道与油价属于油站公共资源，所有油机共用，不随单台油机分别配置。</div>

      <!-- 数据推送形式 -->
      <section class="space-y-2">
        <div class="text-[13px] font-medium">数据推送形式</div>
        <div class="flex items-center gap-2">
          <select
            v-model="form.pushMode"
            class="px-2 py-1.5 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 text-[13px]"
          >
            <option v-for="m in PUSH_MODES" :key="m.value" :value="m.value">{{ m.label }}</option>
          </select>
          <span class="text-[11px] text-mute">加油过程进度与加油完成订单数据均按此形式推送</span>
        </div>

        <!-- RabbitMQ -->
        <div v-if="form.pushMode === 'rabbitmq'" class="rounded-lg border border-line bg-ink-850 p-2.5 space-y-2">
          <div class="text-[12px] text-mute">RabbitMQ 服务器（AMQP 端口，默认 5672）</div>
          <div class="grid grid-cols-3 gap-2">
            <label class="block col-span-2">
              <span class="text-[11px] text-mute">服务器地址</span>
              <input
                v-model="form.rabbitmq.host"
                placeholder="10.88.0.81"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
              />
            </label>
            <label class="block">
              <span class="text-[11px] text-mute">端口</span>
              <input
                v-model.number="form.rabbitmq.port"
                type="number"
                min="1"
                max="65535"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 text-[13px]"
              />
            </label>
            <label class="block">
              <span class="text-[11px] text-mute">用户名</span>
              <input
                v-model="form.rabbitmq.username"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
              />
            </label>
            <label class="block">
              <span class="text-[11px] text-mute">口令</span>
              <input
                v-model="form.rabbitmq.password"
                type="password"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
              />
            </label>
            <label class="block">
              <span class="text-[11px] text-mute">虚拟主机</span>
              <input
                v-model="form.rabbitmq.vhost"
                placeholder="/"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
              />
            </label>
          </div>
          <label class="block">
            <span class="text-[11px] text-mute">交换机</span>
            <input
              v-model="form.rabbitmq.exchange"
              class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
            />
          </label>
          <label class="block">
            <span class="text-[11px] text-mute">进度路由键（{dispenser} / {nozzle} 为占位符）</span>
            <input
              v-model="form.rabbitmq.routingKeyProgress"
              class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
            />
          </label>
          <label class="block">
            <span class="text-[11px] text-mute">订单路由键（{dispenser} / {nozzle} 为占位符）</span>
            <input
              v-model="form.rabbitmq.routingKeyOrder"
              class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
            />
          </label>
        </div>

        <!-- HTTP -->
        <div v-else-if="form.pushMode === 'http'" class="rounded-lg border border-line bg-ink-850 p-2.5 space-y-2">
          <div class="text-[12px] text-mute">HTTP 接口（以 JSON 形式 POST 推送）</div>
          <label class="block">
            <span class="text-[11px] text-mute">接口基址</span>
            <input
              v-model="form.http.baseUrl"
              placeholder="http://10.88.0.81:18083"
              class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
            />
          </label>
          <div class="grid grid-cols-2 gap-2">
            <label class="block">
              <span class="text-[11px] text-mute">进度推送路径</span>
            <input
                v-model="form.http.pathProgress"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
              />
            </label>
            <label class="block">
              <span class="text-[11px] text-mute">订单推送路径</span>
              <input
                v-model="form.http.pathOrder"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
              />
            </label>
          </div>
          <div class="grid grid-cols-2 gap-2">
            <label class="block">
              <span class="text-[11px] text-mute">鉴权令牌（可选）</span>
              <input
                v-model="form.http.token"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
              />
            </label>
            <label class="block">
              <span class="text-[11px] text-mute">超时（秒）</span>
              <input
                v-model.number="form.http.timeoutSec"
                type="number"
                min="1"
                max="60"
                class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 text-[13px]"
              />
            </label>
          </div>
        </div>
      </section>

      <!-- 统一油价 -->
      <section class="space-y-2">
        <div class="text-[13px] font-medium">油价（元 / 升，两位小数）</div>
        <div class="grid grid-cols-3 gap-2">
          <label v-for="f in props.fuels" :key="f.code" class="block rounded-lg border border-line bg-ink-850 px-2 py-1.5">
            <span class="flex items-center gap-1.5 text-[12px]">
              <span class="w-1.5 h-1.5 rounded-full shrink-0" :style="{ background: f.color }"></span>
              <span class="truncate">{{ f.code }}</span>
              <span class="text-[11px] text-mute">{{ f.category }}</span>
            </span>
            <input
              :value="priceOf(f.code)"
              type="number"
              step="0.01"
              min="0"
              class="mt-1 w-full px-2 py-1 rounded-md bg-white border border-line outline-none focus:border-accent-2/60 font-mono text-[13px]"
              @input="setPrice(f.code, ($event.target as HTMLInputElement).value)"
            />
          </label>
        </div>
      </section>

      <div class="flex justify-end gap-2 pt-1 border-t border-line">
        <button class="px-3 py-1.5 rounded-md border border-line text-[13px] text-mute hover:text-fg transition" @click="emit('close')">
          取消
        </button>
        <button class="px-3 py-1.5 rounded-md border border-accent/50 text-[13px] text-accent hover:bg-accent/10 transition" @click="emit('submit', { ...form })">
          保存
        </button>
      </div>
    </div>
  </div>
</template>
