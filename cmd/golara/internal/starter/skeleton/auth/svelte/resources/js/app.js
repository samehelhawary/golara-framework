import { createBridgeApp, resolvePageComponent } from '@golara/bridge-svelte';

const appName = document.title || 'Golara';

createBridgeApp({
    title: (title) => (title ? `${title} - ${appName}` : appName),
    resolve: (name) => resolvePageComponent(`./Pages/${name}.svelte`, import.meta.glob('./Pages/**/*.svelte')),
    progress: { color: '#4B5563' },
});
