<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api } from '../api'
import type { InspectResult, ProtocolMeta, VersionOption } from '../types'

const props = defineProps<{
  versions: VersionOption[]
  defaultVersion?: string
}>()

// 平台协议：auto 自动识别，其余为后端已注册的平台协议（预留其它平台协议扩展）
const protocol = ref('auto')
const protocols = ref<ProtocolMeta[]>([])
// 云快充版本：auto 自动识别 / V15~V21（版本列表与模拟器配置一致）
const version = ref('auto')
const input = ref('')
const result = ref<InspectResult | null>(null)
const loading = ref(false)
const error = ref('')

// 协议加载失败时的兜底（与后端内置注册保持一致）
const FALLBACK_PROTOCOLS: ProtocolMeta[] = [{ code: 'ykc', name: '云快充', needVersion: true }]

onMounted(async () => {
  try {
    const list = await api.decodeProtocols()
    protocols.value = list.length ? list : FALLBACK_PROTOCOLS
  } catch {
    protocols.value = FALLBACK_PROTOCOLS
  }
})

// 平台协议单选项：自动识别 + 后端注册的协议列表
const protocolOptions = computed(() => [
  { code: 'auto', name: '自动识别', needVersion: false },
  ...protocols.value.map((p) => ({ code: p.code, name: p.name, needVersion: !!p.needVersion })),
])

// 当前选中的协议（是否需要选择版本由协议自身声明）
const currentProtocol = computed(() => protocolOptions.value.find((p) => p.code === protocol.value) ?? null)
const needVersion = computed(() => !!currentProtocol.value?.needVersion)

// 版本选择器选项：自动识别 + 模拟器配置中的协议版本
const versionOptions = computed(() => {
  const list = props.versions.map((v) => ({ code: v.code, desc: v.desc }))
  return list.length ? list : [{ code: props.defaultVersion || 'V15', desc: '云快充1.5' }]
})

// 协议版本单选项：自动识别 + 各协议版本
const versionRadioOptions = computed(() => [
  { code: 'auto', label: '自动识别' },
  ...versionOptions.value.map((v) => ({ code: v.code, label: `${v.desc}（${v.code}）` })),
])

const placeholder =
  '粘贴 16 进制报文，例如：\n68 0D FF FF 00 03 37 00 00 05 27 00 04 01 00 F6 3D\n支持空格、换行、逗号、0x 前缀，Ctrl+Enter 解析'

const offsetText = (n: number) => '0x' + n.toString(16).toUpperCase().padStart(2, '0')

const formatRaw = (raw: string) => {
  if (!raw) return '（空）'
  // 长字节串按 2 字符分组，便于与报文核对
  return raw.replace(/(..)/g, '$1 ').trim()
}

const isHexLike = (text: string) => {
  const cleaned = text.replace(/0[xX]/g, '').replace(/[\s,;:_|\-]/g, '')
  return cleaned.length > 0 && /^[0-9a-fA-F]+$/.test(cleaned)
}

const parse = async () => {
  const text = input.value.trim()
  if (!text) {
    error.value = '请输入要解析的 16 进制报文'
    result.value = null
    return
  }
  if (!isHexLike(text)) {
    error.value = '报文包含非十六进制字符，请检查输入'
    result.value = null
    return
  }
  if (text.replace(/0[xX]/g, '').replace(/[\s,;:_|\-]/g, '').length % 2 !== 0) {
    error.value = '十六进制字符数必须为偶数'
    result.value = null
    return
  }
  loading.value = true
  try {
    const ver = needVersion.value ? version.value : 'auto'
    const res = await api.decodeMessage(text, protocol.value, ver)
    result.value = res
    error.value = res.ok ? '' : res.error ?? '报文解析失败'
  } catch (e) {
    result.value = null
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    loading.value = false
  }
}

const clear = () => {
  input.value = ''
  result.value = null
  error.value = ''
}

const onProtocolChange = () => {
  if (!needVersion.value) version.value = 'auto'
  if (input.value.trim()) void parse()
}

const onVersionChange = () => {
  if (input.value.trim()) void parse()
}
</script>

<template>
  <div class="flex-1 min-w-0 flex flex-col gap-2.5 min-h-0">
    <!-- 输入区 -->
    <section class="panel shrink-0 p-3.5 flex flex-col gap-2.5">
      <div class="flex flex-col gap-2 text-[12px]">
        <div class="flex items-center gap-2 flex-wrap">
          <div class="flex items-center gap-1.5 flex-wrap" role="radiogroup" aria-label="平台协议">
            <label class="text-mute mr-0.5">平台协议</label>
            <label
              v-for="p in protocolOptions"
              :key="p.code"
              class="px-2.5 py-1 rounded-md border flex items-center gap-1.5 cursor-pointer select-none transition"
              :class="
                protocol === p.code
                  ? 'border-accent/50 bg-accent/10 text-accent'
                  : 'border-line text-fg-soft hover:border-accent/30 hover:text-fg'
              "
            >
              <input
                v-model="protocol"
                type="radio"
                name="decode-protocol"
                class="sr-only"
                :value="p.code"
                @change="onProtocolChange"
              />
              <span
                class="w-3 h-3 rounded-[2px] border shrink-0 transition"
                :class="protocol === p.code ? 'border-accent bg-accent' : 'border-mute/60 bg-transparent'"
              />
              <span class="whitespace-nowrap">{{ p.name }}</span>
            </label>
          </div>

          <div class="flex-1" />
          <button
            class="px-3 py-1 rounded-md border border-accent/40 text-accent hover:bg-accent/10 transition disabled:opacity-50"
            :disabled="loading"
            @click="parse"
          >
            {{ loading ? '解析中…' : '解析' }}
          </button>
          <button
            class="px-2.5 py-1 rounded-md border border-line text-mute hover:text-fg transition"
            @click="clear"
          >
            清空
          </button>
        </div>

        <div v-if="needVersion" class="flex items-center gap-1.5 flex-wrap" role="radiogroup" aria-label="协议版本">
          <label class="text-mute mr-0.5">协议版本</label>
          <label
            v-for="v in versionRadioOptions"
            :key="v.code"
            class="px-2.5 py-1 rounded-md border flex items-center gap-1.5 cursor-pointer select-none transition"
            :class="
              version === v.code
                ? 'border-accent-2/50 bg-accent-2/10 text-accent-2'
                : 'border-line text-fg-soft hover:border-accent-2/30 hover:text-fg'
            "
          >
            <input
              v-model="version"
              type="radio"
              name="decode-version"
              class="sr-only"
              :value="v.code"
              @change="onVersionChange"
            />
            <span
              class="w-3 h-3 rounded-full border shrink-0 transition"
              :class="version === v.code ? 'border-accent-2 bg-accent-2' : 'border-mute/60 bg-transparent'"
            />
            <span class="whitespace-nowrap">{{ v.label }}</span>
          </label>
        </div>

        <div class="text-[11px] text-mute">
          {{ needVersion ? '协议版本可不选，未指定时自动识别' : '按已支持协议依次自动匹配，未识别报文展示原始字节视图' }}
        </div>
      </div>

      <textarea
        v-model="input"
        :placeholder="placeholder"
        spellcheck="false"
        rows="4"
        class="field w-full px-3 py-2 font-mono text-[12px] leading-relaxed resize-y break-all"
        @keydown.ctrl.enter.prevent="parse"
      />
    </section>

    <!-- 解析结果 -->
    <section class="panel flex-1 min-h-0 overflow-auto p-3.5 flex flex-col gap-3">
      <div
        v-if="error"
        class="rounded-lg border border-rose-400/50 bg-rose-500/5 px-3 py-2 text-[12px] text-rose-600"
      >
        {{ error }}
      </div>

      <template v-if="result && result.ok">
        <!-- 概要 -->
        <div class="flex items-center gap-2 flex-wrap text-[12px]">
          <span class="px-2 py-0.5 rounded-md bg-accent-2/10 text-accent-2 border border-accent-2/25 font-medium">
            {{ result.protocolDesc }}
          </span>
          <span
            v-if="result.version"
            class="px-2 py-0.5 rounded-md bg-accent/10 text-accent border border-accent/25 font-medium"
          >
            {{ result.versionDesc }}（{{ result.version }}）
            <span v-if="result.detected" class="text-[11px] opacity-70">· 自动识别</span>
          </span>
          <span v-if="result.cmd" class="px-2 py-0.5 rounded-md bg-ink-850 border border-line font-mono">
            {{ result.cmd }} {{ result.cmdDesc }}
          </span>
          <span v-if="result.direction" class="px-2 py-0.5 rounded-md bg-ink-850 border border-line text-mute">
            {{ result.direction }}
          </span>
          <span class="text-mute">{{ result.byteLen }} 字节</span>
        </div>

        <div v-if="result.summary" class="text-[12px] text-fg-soft bg-ink-850 border border-line rounded-lg px-3 py-2 break-all">
          {{ result.summary }}
        </div>

        <div v-if="result.hex" class="text-[11px] text-mute break-all">
          <span class="mr-1.5">原始报文</span>
          <span class="font-mono text-fg-soft">{{ formatRaw(result.hex) }}</span>
        </div>

        <div
          v-for="note in result.notes ?? []"
          :key="note"
          class="rounded-lg border border-amber-400/40 bg-amber-400/5 px-3 py-2 text-[12px] text-amber-600"
        >
          {{ note }}
        </div>

        <!-- 分组字段表 -->
        <div v-for="sec in result.sections ?? []" :key="sec.title" class="flex flex-col gap-1.5">
          <div class="flex items-center gap-2">
            <span class="text-[12px] font-semibold">{{ sec.title }}</span>
            <span class="text-[11px] text-mute">{{ (sec.fields ?? []).length }} 项</span>
            <span class="flex-1 h-px bg-line" />
          </div>
          <div class="overflow-x-auto rounded-lg border border-line">
            <table class="w-full text-[12px] border-collapse">
              <thead>
                <tr class="bg-ink-850 text-mute text-left">
                  <th class="px-2.5 py-1.5 font-medium whitespace-nowrap">字段</th>
                  <th class="px-2.5 py-1.5 font-medium whitespace-nowrap">偏移</th>
                  <th class="px-2.5 py-1.5 font-medium whitespace-nowrap">长度</th>
                  <th class="px-2.5 py-1.5 font-medium whitespace-nowrap">原始字节</th>
                  <th class="px-2.5 py-1.5 font-medium whitespace-nowrap">解析值</th>
                  <th class="px-2.5 py-1.5 font-medium whitespace-nowrap">说明</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(f, i) in sec.fields ?? []"
                  :key="sec.title + i + f.name"
                  class="border-t border-line hover:bg-ink-850/70 transition-colors"
                >
                  <td class="px-2.5 py-1.5 text-fg whitespace-nowrap">{{ f.name }}</td>
                  <td class="px-2.5 py-1.5 font-mono text-mute whitespace-nowrap">{{ offsetText(f.offset) }}</td>
                  <td class="px-2.5 py-1.5 text-mute whitespace-nowrap">{{ f.length }} B</td>
                  <td class="px-2.5 py-1.5 font-mono text-[11px] text-fg-soft break-all max-w-[280px]">
                    {{ formatRaw(f.raw) }}
                  </td>
                  <td class="px-2.5 py-1.5 text-accent break-all min-w-[160px]">{{ f.value }}</td>
                  <td class="px-2.5 py-1.5 text-mute">{{ f.desc }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>

      <template v-else-if="!error">
        <div class="flex-1 grid place-items-center text-[12px] text-mute py-10">
          <div class="text-center leading-relaxed">
            <div class="text-[13px] text-fg-soft mb-1">粘贴 16 进制报文后点击「解析」</div>
            <div>已支持的平台协议将展示帧结构与消息体逐字段内容；未识别报文展示原始字节视图</div>
          </div>
        </div>
      </template>
    </section>
  </div>
</template>
