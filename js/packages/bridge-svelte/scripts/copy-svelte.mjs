// Copies the .svelte components to dist next to the compiled modules: a
// Svelte application compiles them with its own Svelte version.
import { copyFileSync, readdirSync } from 'node:fs';

for (const name of readdirSync('src')) {
    if (name.endsWith('.svelte') || name === 'svelte.d.ts') copyFileSync(`src/${name}`, `dist/${name}`);
}
