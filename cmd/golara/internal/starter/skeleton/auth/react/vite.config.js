import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import golara from './vite.golara.js';

export default defineConfig({
    plugins: [
        golara({ input: ['resources/css/app.css', 'resources/js/app.jsx'], ssr: 'resources/js/ssr.jsx' }),
        react(),
        tailwindcss(),
    ],
    resolve: {
        // import Modal from '@/Components/Modal'
        alias: { '@': fileURLToPath(new URL('./resources/js', import.meta.url)) },
    },
});
