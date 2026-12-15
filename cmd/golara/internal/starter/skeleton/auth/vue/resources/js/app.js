import { createApp, createSSRApp, h } from 'vue';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-vue';

const appName = import.meta.env.VITE_APP_NAME || 'Golara';

createBridgeApp({
    title: (title) => (title ? `${title} - ${appName}` : appName),
    resolve: (name) => resolvePageComponent(`./Pages/${name}.vue`, import.meta.glob('./Pages/**/*.vue')),
    // The server rendered the page when it is not empty: hydrate it.
    setup: ({ el, App, props, plugin }) =>
        (el.hasChildNodes() ? createSSRApp : createApp)({ render: () => h(App, props) })
            .use(plugin)
            .mount(el),
    progress: { color: '#4B5563' },
});
