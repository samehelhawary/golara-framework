import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    // Tests use the core's sources, so they need no build.
    resolve: { alias: { '@golara/bridge': fileURLToPath(new URL('../bridge/src/index.ts', import.meta.url)) } },
    test: { environment: 'jsdom' },
});
