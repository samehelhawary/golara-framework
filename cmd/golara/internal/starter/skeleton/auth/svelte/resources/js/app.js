import { createBridgeApp, resolvePageComponent } from '@golara/bridge-svelte';

const appName = import.meta.env.VITE_APP_NAME || 'Golara';

createBridgeApp({
    title: (title) => (title ? `${title} - ${appName}` : appName),
    resolve: (name) => resolvePageComponent(`./Pages/${name}.svelte`, import.meta.glob('./Pages/**/*.svelte')),
    progress: { color: '#4B5563' },
});
