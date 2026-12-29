<script setup lang="ts">
import type { DrawerItem } from '../types'

defineProps<{
  items: DrawerItem[]
  active: string
  title: string
}>()

const emit = defineEmits<{ (e: 'update:active', key: string): void }>()
</script>

<template>
  <div class="flex h-full min-h-0 shrink-0">
    <!-- 右侧竖排菜单：默认收起，仅展示按钮 -->
    <div class="panel w-[52px] shrink-0 flex flex-col items-center gap-1.5 py-2.5">
      <button
        v-for="item in items"
        :key="item.key"
        class="relative w-[38px] py-2 rounded-lg flex flex-col items-center gap-1.5 transition"
        :class="active === item.key
          ? 'bg-accent-2/10 text-accent-2 ring-1 ring-accent-2/30'
          : 'text-mute hover:text-fg hover:bg-ink-850'"
        :title="item.label"
        @click="emit('update:active', active === item.key ? '' : item.key)"
      >
        <svg v-if="item.icon === 'info'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" class="w-[18px] h-[18px]">
          <rect x="3" y="4" width="18" height="16" rx="2" />
          <path d="M7 9h10M7 13h10M7 17h6" stroke-linecap="round" />
        </svg>
        <svg v-else-if="item.icon === 'activity'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" class="w-[18px] h-[18px]">
          <path d="M3 12h4l3-7 4 14 3-7h4" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <svg v-else-if="item.icon === 'order'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" class="w-[18px] h-[18px]">
          <path d="M6 3h12v18l-3-2-3 2-3-2-3 2V3Z" stroke-linejoin="round" />
          <path d="M9 8h6M9 12h6" stroke-linecap="round" />
        </svg>
        <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" class="w-[18px] h-[18px]">
          <path d="M4 7h16M4 12h10M4 17h16" stroke-linecap="round" />
          <path d="m16 9 3 3-3 3" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
        <span
          class="text-[10px] leading-[1.15] tracking-wider text-center whitespace-pre-line"
          style="writing-mode: vertical-rl; text-orientation: upright"
        >{{ item.label }}</span>
        <span
          v-if="item.badge !== undefined && item.badge !== ''"
          class="absolute -top-1 -right-1 min-w-[15px] h-[15px] px-0.5 rounded-full bg-accent-2 text-white text-[9px] leading-[15px] text-center font-mono"
        >{{ item.badge }}</span>
      </button>
    </div>

    <!-- 抽屉：从右侧平滑扇出 -->
    <div
      class="min-h-0 overflow-hidden transition-[width,margin-left] duration-300 ease-out"
      :class="active ? 'w-[368px] ml-2.5' : 'w-0'"
    >
      <div
        class="panel w-[368px] h-full flex flex-col transition-[opacity,transform] duration-300 ease-out"
        :class="active ? 'opacity-100 translate-x-0' : 'opacity-0 translate-x-8 pointer-events-none'"
      >
        <header class="flex items-center gap-2 px-3.5 py-2.5 border-b border-line shrink-0">
          <span class="text-[13px] font-semibold">{{ title }}</span>
          <div class="flex-1" />
          <button
            class="w-6 h-6 rounded-md text-mute hover:text-fg hover:bg-ink-850 grid place-items-center transition"
            title="收起抽屉"
            @click="emit('update:active', '')"
          >
            ✕
          </button>
        </header>
        <div class="flex-1 min-h-0 overflow-y-auto p-3.5">
          <slot />
        </div>
      </div>
    </div>
  </div>
</template>
