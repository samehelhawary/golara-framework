<script setup>
import { onMounted, onUnmounted, ref, watch } from 'vue';

const props = defineProps({
    show: { type: Boolean, default: false },
    maxWidth: { type: String, default: '2xl' },
    closeable: { type: Boolean, default: true },
});
const emit = defineEmits(['close']);

const widths = { sm: 'sm:max-w-sm', md: 'sm:max-w-md', lg: 'sm:max-w-lg', xl: 'sm:max-w-xl', '2xl': 'sm:max-w-2xl' };

// The dialog goes to <body> once mounted: a page the server rendered
// has nothing there to hydrate.
const mounted = ref(false);
onMounted(() => (mounted.value = true));

const close = () => {
    if (props.closeable) emit('close');
};
const closeOnEscape = (e) => {
    if (e.key === 'Escape' && props.show) close();
};

watch(
    () => props.show,
    (show) => {
        document.body.style.overflow = show ? 'hidden' : '';
        if (show) document.addEventListener('keydown', closeOnEscape);
        else document.removeEventListener('keydown', closeOnEscape);
    },
);
onUnmounted(() => {
    document.removeEventListener('keydown', closeOnEscape);
    document.body.style.overflow = '';
});
</script>

<template>
    <Teleport v-if="mounted" to="body">
        <div v-if="show" class="fixed inset-0 overflow-y-auto px-4 py-6 sm:px-0 z-50 flex items-center" role="dialog" aria-modal="true">
            <div class="fixed inset-0 bg-gray-500/75 dark:bg-gray-900/75" @click="close"></div>
            <div class="relative mb-6 bg-white dark:bg-gray-800 rounded-lg overflow-hidden shadow-xl sm:w-full sm:mx-auto" :class="widths[maxWidth]">
                <slot />
            </div>
        </div>
    </Teleport>
</template>
