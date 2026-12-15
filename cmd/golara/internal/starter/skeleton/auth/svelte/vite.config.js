import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import golara from './vite.golara.js';

export default defineConfig({
    plugins: [
        golara({ input: ['resources/css/app.css', 'resources/js/app.js'], ssr: 'resources/js/ssr.js' }),
        svelte(),
        tailwindcss(),
    ],
    resolve: {
        // import Modal from '@/Components/Modal'
        alias: { '@': fileURLToPath(new URL('./resources/js', import.meta.url)) },
    },
});
