// The server-side rendering bundle: "npm run build" writes it to
// bootstrap/ssr, and "golara bridge:start-ssr" runs it. It renders the
// first visit of a page, which the browser then hydrates.
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-vue';
import { createServer } from '@golara/bridge-vue/server';

const appName = import.meta.env.VITE_APP_NAME || 'Golara';

createServer((page) =>
    createBridgeApp({
        page,
        render: renderToString,
        title: (title) => (title ? `${title} - ${appName}` : appName),
        resolve: (name) => resolvePageComponent(`./Pages/${name}.vue`, import.meta.glob('./Pages/**/*.vue', { eager: true })),
        setup: ({ App, props, plugin }) => createSSRApp({ render: () => h(App, props) }).use(plugin),
    }),
);
