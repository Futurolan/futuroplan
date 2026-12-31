<script setup lang="ts">
import { computed } from 'vue'
import { iconOf, shortLabel } from '../devices'
import { markerHTML } from '../markers'
import { state, statusOf, type Device } from '../state'

const props = defineProps<{ device: Pick<Device, 'id' | 'name' | 'type' | 'roleId' | 'deployment'> }>()
const html = computed(() =>
  state.value
    ? markerHTML({ icon: iconOf(props.device, state.value), label: shortLabel(props.device.name), detail: '', large: false, unsaved: false, state: statusOf(props.device)?.state ?? null })
    : '',
)
</script>

<template>
  <!-- eslint-disable-next-line vue/no-v-html -- built and escaped by markerHTML -->
  <span class="mark" aria-hidden="true" v-html="html"></span>
</template>

<style scoped>
.mark {
  display: inline-flex;
  flex: none;
}
</style>
