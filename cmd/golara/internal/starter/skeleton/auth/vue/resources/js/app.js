import { createApp, h } from 'vue';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-vue';

const appName = document.title || 'Golara';

createBridgeApp({
    title: (title) => (title ? `${title} - ${appName}` : appName),
    resolve: (name) => resolvePageComponent(`./Pages/${name}.vue`, import.meta.glob('./Pages/**/*.vue')),
    setup: ({ el, App, props, plugin }) => createApp({ render: () => h(App, props) }).use(plugin).mount(el),
    progress: { color: '#4B5563' },
});
