import { defineConfig } from 'vite';
import tailwindcss from '@tailwindcss/vite';
import golara from './vite.golara.js';

export default defineConfig({
    plugins: [
        golara({ input: ['resources/css/app.css', 'resources/js/app.js'] }),
        tailwindcss(),
    ],
});
