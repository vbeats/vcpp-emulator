<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { AppConfig, VersionOption } from '../types'
import type { ModuleKey } from '../modules'

const props = defineProps<{
  config: AppConfig | null
  versions: VersionOption[]
  online: number
  total: number
  module: ModuleKey
  pushTarget?: string
  pushConnected?: boolean
}>()
const emit = defineEmits<{
  (e: 'save', cfg: AppConfig): void
  (e: 'startAll'): void
  (e: 'stopAll'): void
  (e: 'openGasConfig'): void
  (e: 'connectPush'): void
  (e: 'disconnectPush'): void
}>()

const host = ref('')
const port = ref(9847)
const version = ref('V15')

const moduleShort = computed(() => {
  if (props.module === 'charge') return '充'
  if (props.module === 'gas') return '油'
  return '析'
})

const moduleSubtitle = computed(() => {
  if (props.module === 'charge') return '充电桩 · 云快充 V1.5 ~ V2.1'
  if (props.module === 'gas') return '加油机 · 加油流程与数据推送'
  return '报文解析 · 十六进制报文逐字段展示'
})

watch(
  () => props.config,
  (cfg) => {
    if (!cfg) return
    host.value = cfg.server.host
    port.value = cfg.server.port
    version.value = cfg.server.version
  },
  { immediate: true, deep: true },
)

// 切换协议版本时自动带出该版本对应的默认端口
const onVersionChange = () => {
  const v = props.versions.find((it) => it.code === version.value)
  if (v) port.value = v.port
}

const dirty = () => {
  const c = props.config
  if (!c) return false
  return host.value !== c.server.host || port.value !== c.server.port || version.value !== c.server.version
}

const save = () => {
  if (!props.config) return
  emit('save', { ...props.config, server: { host: host.value, port: Number(port.value), version: version.value } })
}
</script>

<template>
  <header class="panel flex items-center gap-3 px-4 py-2.5 shrink-0">
    <div class="flex items-center gap-2.5">
      <div class="w-8 h-8 rounded-xl bg-gradient-to-br from-accent to-accent-2 grid place-items-center text-white font-bold text-[15px] shadow-sm">
        {{ moduleShort }}
      </div>
      <div class="leading-tight">
        <div class="text-[14px] font-semibold tracking-wide">
          设备模拟器
        </div>
        <div class="text-[11px] text-mute">
          {{ moduleSubtitle }}
        </div>
      </div>
    </div>

    <div class="w-px h-7 bg-line mx-0.5" />

    <!-- 充电桩：服务端连接 -->
    <div v-if="props.module === 'charge'" class="flex items-center gap-2 text-[12px]">
      <label class="text-mute">服务端</label>
      <input
        v-model="host"
        class="field w-32 px-2.5 py-1 font-mono"
        placeholder="IP / 域名"
      />
      <span class="text-mute">:</span>
      <input
        v-model.number="port"
        type="number"
        class="field w-20 px-2.5 py-1 font-mono"
      />
      <select
        v-model="version"
        class="field px-2.5 py-1"
        @change="onVersionChange"
      >
        <option v-for="v in versions" :key="v.code" :value="v.code">{{ v.desc }} · {{ v.port }}</option>
      </select>
      <button
        class="px-2.5 py-1 rounded-md border text-[12px] transition"
        :class="dirty() ? 'border-accent/50 text-accent hover:bg-accent/10' : 'border-line text-mute'"
        @click="save"
      >
        保存
      </button>
    </div>

    <!-- 加油站：数据推送形式 -->
    <div v-else-if="props.module === 'gas'" class="flex items-center gap-2 text-[12px]">
      <label class="text-mute">数据推送</label>
      <span class="flex items-center gap-1.5 px-2 py-1 rounded-md bg-ink-850 border border-line font-mono max-w-[380px]">
        <span
          class="w-1.5 h-1.5 rounded-full shrink-0"
          :class="props.pushConnected ? 'bg-accent' : 'bg-mute'"
        />
        <span class="truncate">{{ props.pushTarget || '未启用数据推送' }}</span>
      </span>
      <button
        class="px-2.5 py-1 rounded-md border border-accent/40 text-[12px] text-accent hover:bg-accent/10 transition disabled:opacity-50"
        title="连接数据推送通道"
        :disabled="props.pushConnected"
        @click="emit('connectPush')"
      >
        连接
      </button>
      <button
        class="px-2.5 py-1 rounded-md border border-line text-[12px] text-mute hover:text-fg transition disabled:opacity-50"
        title="断开数据推送通道"
        :disabled="!props.pushConnected"
        @click="emit('disconnectPush')"
      >
        断开
      </button>
      <button
        class="px-2.5 py-1 rounded-md border border-line text-[12px] text-mute hover:text-fg transition"
        @click="emit('openGasConfig')"
      >
        配置
      </button>
    </div>

    <!-- 报文解析：工具页说明 -->
    <div v-else class="text-[12px] text-mute">
      输入 16 进制报文即可解析帧结构与逐字段内容
    </div>

    <div class="flex-1" />

    <template v-if="props.module === 'charge'">
      <div class="flex items-center gap-1.5 text-[12px] text-mute">
        <span class="w-1.5 h-1.5 rounded-full" :class="online ? 'bg-accent' : 'bg-mute'" />
        在线 {{ online }} / {{ total }}
      </div>
      <button
        class="px-2.5 py-1 rounded-md border border-accent/40 text-[12px] text-accent hover:bg-accent/10 transition"
        title="手动连接全部充电桩"
        @click="emit('startAll')"
      >
        全部连接
      </button>
      <button
        class="px-2.5 py-1 rounded-md border border-line text-[12px] text-mute hover:text-fg transition"
        title="断开全部充电桩连接"
        @click="emit('stopAll')"
      >
        全部断开
      </button>
    </template>
    <template v-else-if="props.module === 'gas'">
      <div class="flex items-center gap-1.5 text-[12px] text-mute">
        <span class="w-1.5 h-1.5 rounded-full" :class="online ? 'bg-accent animate-pulse' : 'bg-mute'" />
        加油机 {{ total }} 台 · 加油中 {{ online }} 枪
      </div>
    </template>
  </header>
</template>
