<script setup>
import { onMounted, ref } from 'vue';

const model = defineModel({ type: String, required: true });
const props = defineProps({ isFocused: { type: Boolean, default: false } });
const input = ref(null);

onMounted(() => {
    if (props.isFocused) input.value.focus();
});

defineExpose({ focus: () => input.value.focus() });
</script>

<template>
    <input
        ref="input"
        v-model="model"
        class="border-gray-300 dark:border-gray-700 dark:bg-gray-900 dark:text-gray-300 focus:border-indigo-500 dark:focus:border-indigo-600 focus:ring-indigo-500 dark:focus:ring-indigo-600 rounded-md shadow-sm"
    />
</template>
