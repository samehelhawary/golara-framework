<script setup>
import { Head, Link } from '@golara/bridge-vue';

defineProps({ auth: { type: Object, required: true } });
</script>

<template>
    <Head title="Welcome" />

    <div class="min-h-screen bg-gray-50 text-gray-900 dark:bg-gray-900 dark:text-gray-100">
        <nav class="flex justify-end gap-3 p-6">
            <Link v-if="auth.user" href="/dashboard" class="rounded border border-gray-300 dark:border-gray-700 px-5 py-1.5 text-sm hover:border-gray-500">
                Dashboard
            </Link>
            <template v-else>
                <Link href="/login" class="rounded border border-transparent px-5 py-1.5 text-sm hover:border-gray-300 dark:hover:border-gray-700">Log in</Link>
                <Link href="/register" class="rounded border border-gray-300 dark:border-gray-700 px-5 py-1.5 text-sm hover:border-gray-500">Register</Link>
            </template>
        </nav>
        <main class="mx-auto mt-16 max-w-2xl px-6">
            <h1 class="mb-2 text-2xl font-semibold">Let's get started</h1>
            <p class="leading-relaxed text-gray-600 dark:text-gray-400">
                This application runs on Golara with Vue. Edit <code>routes/web.go</code> and <code>resources/js/Pages/Welcome.vue</code>; with
                <code>npm run dev</code> running, the page reloads as you save.
            </p>
            <ul class="mt-4 list-disc space-y-2 pl-5 text-gray-600 dark:text-gray-400">
                <li>Create a model, migration, factory and controller: <code>golara make:model Post -mfc</code></li>
                <li>Render a page from a controller: <code>bridge.Render(c, "Posts/Index", props)</code></li>
                <li>Run the tests: <code>go test ./...</code></li>
            </ul>
        </main>
    </div>
</template>
