import {
    defineComponent,
    h,
    markRaw,
    reactive,
    readonly,
    ref,
    shallowRef,
    type App as VueApp,
    type Component,
    type DefineComponent,
    type PropType,
} from 'vue';
import { defaultExport, readInitialPage, router, type Page, type ProgressOptions } from '@golara/bridge';
import { Link } from './link.js';
import { Head } from './head.js';
import { setTitleCallback, type TitleCallback } from './title.js';

export type { TitleCallback };

/** A page component; layout wraps it in a persistent layout component (or a list of them, outermost first). */
export type PageComponent = Component & { layout?: Component | Component[] };

/** Resolves a component name to the component or its module. */
export type Resolver = (name: string) => unknown | Promise<unknown>;

const current = reactive<Page>({ component: '', props: { errors: {} }, url: '', version: '' });

/** The current page, reactive: its component, props, URL and version. */
export function usePage<Props extends Record<string, unknown> = Record<string, unknown>>(): Readonly<Page<Props>> {
    return readonly(current) as Readonly<Page<Props>>;
}

export interface AppProps {
    initialPage: Page;
    initialComponent: PageComponent;
    resolveComponent: (name: string) => Promise<PageComponent>;
    titleCallback?: TitleCallback;
    progress?: ProgressOptions | false;
}

/** The root component: renders the current page's component with its props. */
export const App = defineComponent({
    name: 'BridgeApp',
    props: {
        initialPage: { type: Object as PropType<Page>, required: true },
        initialComponent: { type: [Object, Function] as PropType<PageComponent>, required: true },
        resolveComponent: { type: Function as PropType<AppProps['resolveComponent']>, required: true },
        titleCallback: { type: Function as PropType<TitleCallback>, default: undefined },
        progress: { type: [Object, Boolean] as PropType<ProgressOptions | false>, default: undefined },
    },
    setup(props) {
        const component = shallowRef<PageComponent>(markRaw(props.initialComponent));
        const page = shallowRef<Page>(props.initialPage);
        const key = ref(0);
        Object.assign(current, props.initialPage);
        if (props.titleCallback) setTitleCallback(props.titleCallback);

        void router.init({
            initialPage: props.initialPage,
            resolveComponent: props.resolveComponent,
            progress: props.progress,
            swapComponent: ({ component: next, page: nextPage, preserveState }) => {
                if (!(preserveState && next === component.value)) key.value++;
                component.value = markRaw(next as PageComponent);
                page.value = nextPage;
                Object.assign(current, nextPage);
            },
        });

        return () => {
            const child = h(component.value, { ...page.value.props, key: key.value });
            const layout = component.value.layout;
            if (!layout) return child;
            const layouts = Array.isArray(layout) ? layout : [layout];
            return layouts.reduceRight<ReturnType<typeof h>>((inner, l) => h(l, null, { default: () => inner }), child);
        };
    },
}) as DefineComponent<AppProps>;

/** The plugin: registers Link and Head globally and $page. */
export const plugin = {
    install(app: VueApp): void {
        app.component('Link', Link);
        app.component('Head', Head);
        Object.defineProperty(app.config.globalProperties, '$page', { get: () => readonly(current) });
    },
};

export interface CreateAppOptions {
    /** The id of the element the root view rendered; "app" by default. */
    id?: string;
    /** Resolves a component name, usually with resolvePageComponent and import.meta.glob. */
    resolve: Resolver;
    /** Mounts the App: createApp({ render: () => h(App, props) }).use(plugin).mount(el). */
    setup: (options: { el: HTMLElement; App: typeof App; props: AppProps; plugin: typeof plugin }) => void;
    /** Builds the document title from a Head title. */
    title?: TitleCallback;
    /** The progress bar's options, or false for none. */
    progress?: ProgressOptions | false;
}

/** Starts a Bridge application: reads the server's page, resolves its component and calls setup. */
export async function createBridgeApp({ id = 'app', resolve, setup, title, progress }: CreateAppOptions): Promise<void> {
    const { el, page } = readInitialPage(id);
    const resolveComponent = async (name: string) => defaultExport<PageComponent>(await resolve(name));
    const initialComponent = await resolveComponent(page.component);
    setup({ el, App, plugin, props: { initialPage: page, initialComponent, resolveComponent, titleCallback: title, progress } });
}
