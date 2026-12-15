<script setup>
// The services the user can sign in with: the controllers pass those
// .env configures. They are plain links, not Bridge visits: the browser
// leaves for the service.
defineProps({ providers: { type: Array, default: () => [] } });
</script>

<template>
    <template v-if="providers.length">
        <div class="my-6 flex items-center gap-3 text-xs uppercase text-gray-500 dark:text-gray-400">
            <span class="h-px flex-1 bg-gray-200 dark:bg-gray-700"></span>
            or
            <span class="h-px flex-1 bg-gray-200 dark:bg-gray-700"></span>
        </div>
        <div class="space-y-2">
            <a v-for="p in providers" :key="p.name" :href="`/auth/${p.name}/redirect`" class="flex w-full items-center justify-center px-4 py-2 bg-white dark:bg-gray-800 border border-gray-300 dark:border-gray-500 rounded-md font-semibold text-xs text-gray-700 dark:text-gray-300 uppercase tracking-widest shadow-sm hover:bg-gray-50 dark:hover:bg-gray-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 dark:focus:ring-offset-gray-800 transition ease-in-out duration-150">Continue with {{ p.label }}</a>
        </div>
    </template>
</template>
