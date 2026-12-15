import { createRoot, hydrateRoot } from 'react-dom/client';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-react';

const appName = import.meta.env.VITE_APP_NAME || 'Golara';

createBridgeApp({
    title: (title) => (title ? `${title} - ${appName}` : appName),
    resolve: (name) => resolvePageComponent(`./Pages/${name}.jsx`, import.meta.glob('./Pages/**/*.jsx')),
    // The server rendered the page when it is not empty: hydrate it.
    setup: ({ el, App, props }) => (el.hasChildNodes() ? hydrateRoot(el, <App {...props} />) : createRoot(el).render(<App {...props} />)),
    progress: { color: '#4B5563' },
});
