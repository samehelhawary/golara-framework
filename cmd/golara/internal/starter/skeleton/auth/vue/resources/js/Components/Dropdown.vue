<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue';

const props = defineProps({
    align: { type: String, default: 'right' },
    width: { type: String, default: 'w-48' },
    contentClasses: { type: String, default: 'py-1 bg-white dark:bg-gray-700' },
});

const open = ref(false);
const alignment = computed(() => (props.align === 'left' ? 'origin-top-left start-0' : 'origin-top-right end-0'));

const closeOnEscape = (e) => {
    if (open.value && e.key === 'Escape') open.value = false;
};
onMounted(() => document.addEventListener('keydown', closeOnEscape));
onUnmounted(() => document.removeEventListener('keydown', closeOnEscape));
</script>

<template>
    <div class="relative">
        <div @click="open = !open">
            <slot name="trigger" />
        </div>

        <!-- A click outside the menu closes it. -->
        <div v-show="open" class="fixed inset-0 z-40" @click="open = false"></div>

        <div v-show="open" class="absolute z-50 mt-2 rounded-md shadow-lg" :class="[width, alignment]" @click="open = false">
            <div class="rounded-md ring-1 ring-black/5" :class="contentClasses">
                <slot name="content" />
            </div>
        </div>
    </div>
</template>
