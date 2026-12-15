import { fileURLToPath } from 'node:url';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    plugins: [svelte()],
    resolve: {
        // Svelte's browser build, and the core's sources, so tests need no build.
        conditions: ['browser'],
        alias: { '@golara/bridge': fileURLToPath(new URL('../bridge/src/index.ts', import.meta.url)) },
    },
    test: { environment: 'jsdom' },
});
