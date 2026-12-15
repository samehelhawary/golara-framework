// The server-side rendering bundle: "npm run build" writes it to
// bootstrap/ssr, and "golara bridge:start-ssr" runs it. It renders the
// first visit of a page, which the browser then hydrates.
import { renderToString } from 'react-dom/server';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-react';
import { createServer } from '@golara/bridge-react/server';

const appName = import.meta.env.VITE_APP_NAME || 'Golara';

createServer((page) =>
    createBridgeApp({
        page,
        render: renderToString,
        title: (title) => (title ? `${title} - ${appName}` : appName),
        resolve: (name) => resolvePageComponent(`./Pages/${name}.jsx`, import.meta.glob('./Pages/**/*.jsx', { eager: true })),
        setup: ({ App, props }) => <App {...props} />,
    }),
);
