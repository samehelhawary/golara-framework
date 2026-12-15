import { createRoot } from 'react-dom/client';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-react';

const appName = document.title || 'Golara';

createBridgeApp({
    title: (title) => (title ? `${title} - ${appName}` : appName),
    resolve: (name) => resolvePageComponent(`./Pages/${name}.jsx`, import.meta.glob('./Pages/**/*.jsx')),
    setup: ({ el, App, props }) => createRoot(el).render(<App {...props} />),
    progress: { color: '#4B5563' },
});
