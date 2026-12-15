import { fileURLToPath } from 'node:url';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    plugins: [svelte()],
    resolve: {
        // The core's sources, so tests need no build.
        alias: { '@golara/bridge': fileURLToPath(new URL('../bridge/src/index.ts', import.meta.url)) },
    },
    test: {
        projects: [
            // Svelte's browser build, with the components compiled for the browser.
            { extends: true, resolve: { conditions: ['browser'] }, test: { name: 'browser', environment: 'jsdom', exclude: ['test/ssr.test.ts'] } },
            // The components compiled for the server, without a DOM.
            { extends: true, test: { name: 'server', environment: 'node', include: ['test/ssr.test.ts'] } },
        ],
    },
});
