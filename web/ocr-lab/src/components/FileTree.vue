<script setup lang="ts">
import { ref } from 'vue'
import type { TreeNode } from '../api'

// 递归文件树：目录可折叠（根下一级默认展开），图片可点击送入流水线。
// 组件通过文件名自引用实现递归（Vue SFC 特性）。
const props = defineProps<{
  node: TreeNode
  depth: number
  busy: boolean
  activeFront?: string
  activeBack?: string
}>()
const emit = defineEmits<{ (e: 'pick', node: TreeNode): void }>()

const open = ref(props.depth < 1)

function toggle() {
  open.value = !open.value
}

function pick() {
  if (!props.busy) emit('pick', props.node)
}
</script>

<template>
  <div class="tree">
    <template v-if="node.dir">
      <div class="row dir" :style="{ paddingLeft: depth * 14 + 8 + 'px' }" @click="toggle">
        <t-icon :name="open ? 'folder-open' : 'folder'" />
        <span class="name" :title="node.path">{{ node.name }}</span>
      </div>
      <div v-show="open" class="kids">
        <FileTree v-for="c in node.children" :key="c.path" :node="c" :depth="depth + 1" :busy="busy"
          :active-front="activeFront" :active-back="activeBack" @pick="emit('pick', $event)" />
      </div>
    </template>

    <div v-else class="row file" :class="{ front: node.path === activeFront, back: node.path === activeBack, disabled: busy }"
      :style="{ paddingLeft: depth * 14 + 8 + 'px' }" :title="node.path" @click="pick">
      <t-icon name="image" />
      <span class="name">{{ node.name }}</span>
      <span v-if="node.path === activeFront" class="side-tag">正</span>
      <span v-else-if="node.path === activeBack" class="side-tag back">背</span>
    </div>
  </div>
</template>

<style scoped>
.row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding-right: 8px;
  height: 28px;
  font-size: 12.5px;
  border-radius: var(--td-radius-medium);
  cursor: pointer;
  user-select: none;
  color: var(--td-text-color-primary);
}

.row:hover { background: var(--td-bg-color-secondarycontainer); }

.row .name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.row.dir .name { font-weight: 500; }

.row.file { color: var(--td-text-color-secondary); }

.row.file.front {
  background: var(--td-brand-color-light);
  color: var(--td-brand-color);
  font-weight: 600;
}

.row.file.back { color: var(--td-text-color-secondary); }

.row.file.disabled { cursor: not-allowed; opacity: 0.6; }

.side-tag {
  flex: none;
  margin-left: auto;
  font-size: 10px;
  line-height: 1;
  padding: 2px 5px;
  border-radius: 99px;
  background: var(--td-brand-color);
  color: #fff;
}

.side-tag.back {
  background: var(--td-gray-color-5);
  color: #fff;
}

.tree :global(.t-icon) { flex: none; font-size: 15px; }
</style>
