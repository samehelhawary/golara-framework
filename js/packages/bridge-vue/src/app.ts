import {
    defineComponent,
    getCurrentInstance,
    h,
    hasInjectionContext,
    inject,
    provide,
    markRaw,
    reactive,
    readonly,
    ref,
    shallowRef,
    type App as VueApp,
    type Component,
    type DefineComponent,
    type InjectionKey,
    type PropType,
} from 'vue';
import { defaultExport, readInitialPage, router, titleHead, type Page, type ProgressOptions, type RenderResult } from '@golara/bridge';
import { Link } from './link.js';
import { Head } from './head.js';
import { setTitleCallback, type TitleCallback } from './title.js';

export type { TitleCallback };

/** A page component; layout wraps it in a persistent layout component (or a list of them, outermost first). */
export type PageComponent = Component & { layout?: Component | Component[] };

/** Resolves a component name to the component or its module. */
export type Resolver = (name: string) => unknown | Promise<unknown>;

// The page of the browser's App. Each App provides its own page as well:
// on the server, several render at once.
const current = reactive<Page>({ component: '', props: { errors: {} }, url: '', version: '' });
const pageKey: InjectionKey<Readonly<Page>> = Symbol('bridge page');
const pages = new WeakMap<VueApp, Readonly<Page>>();

/** @internal Where Head reports its title while the server renders the page. */
export const headKey: InjectionKey<(title: string) => void> = Symbol('bridge head');

/** The current page, reactive: its component, props, URL and version. */
export function usePage<Props extends Record<string, unknown> = Record<string, unknown>>(): Readonly<Page<Props>> {
    const page = hasInjectionContext() ? inject(pageKey, null) : null;
    return (page ?? readonly(current)) as Readonly<Page<Props>>;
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
        const state = reactive<Page>({ ...props.initialPage });
        provide(pageKey, readonly(state));
        const app = getCurrentInstance()?.appContext.app;
        if (app) pages.set(app, readonly(state));
        if (props.titleCallback) setTitleCallback(props.titleCallback);

        // On the server there is a page to render, and no router.
        if (typeof window !== 'undefined') Object.assign(current, props.initialPage);
        if (typeof window !== 'undefined') void router.init({
            initialPage: props.initialPage,
            resolveComponent: props.resolveComponent,
            progress: props.progress,
            swapComponent: ({ component: next, page: nextPage, preserveState }) => {
                if (!(preserveState && next === component.value)) key.value++;
                component.value = markRaw(next as PageComponent);
                page.value = nextPage;
                Object.assign(state, nextPage);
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
        Object.defineProperty(app.config.globalProperties, '$page', { get: () => pages.get(app) ?? readonly(current) });
    },
};

export interface CreateAppOptions {
    /** The id of the element the root view rendered; "app" by default. */
    id?: string;
    /** Resolves a component name, usually with resolvePageComponent and import.meta.glob. */
    resolve: Resolver;
    /**
     * Mounts the App: createSSRApp({ render: () => h(App, props) }).use(plugin).mount(el) when the server
     * rendered the page, which hydrates it, and createApp otherwise.
     */
    setup: (options: { el: HTMLElement; App: typeof App; props: AppProps; plugin: typeof plugin }) => void;
    /** Builds the document title from a Head title. */
    title?: TitleCallback;
    /** The progress bar's options, or false for none. */
    progress?: ProgressOptions | false;
}

export interface ServerAppOptions extends Omit<CreateAppOptions, 'id' | 'setup' | 'progress'> {
    /** The page to render, which the server got. */
    page: Page;
    /** Renders the application to HTML: renderToString from vue/server-renderer. */
    render: (app: VueApp) => string | Promise<string>;
    /** Returns the application: createSSRApp({ render: () => h(App, props) }).use(plugin). */
    setup: (options: { App: typeof App; props: AppProps; plugin: typeof plugin }) => VueApp;
}

/**
 * Starts a Bridge application: reads the server's page, resolves its component and calls setup.
 * Given a page and render, as in the server-side rendering bundle, it renders the page instead,
 * for createServer: its HTML, and its title as the head.
 */
export async function createBridgeApp(options: ServerAppOptions): Promise<RenderResult>;
export async function createBridgeApp(options: CreateAppOptions): Promise<void>;
export async function createBridgeApp(options: CreateAppOptions | ServerAppOptions): Promise<void | RenderResult> {
    const { resolve, title } = options;
    const resolveComponent = async (name: string) => defaultExport<PageComponent>(await resolve(name));
    if ('page' in options) {
        const { page, render, setup } = options;
        const initialComponent = await resolveComponent(page.component);
        let headTitle: string | undefined;
        const app = setup({ App, plugin, props: { initialPage: page, initialComponent, resolveComponent, titleCallback: title } });
        app.provide(headKey, (t) => (headTitle = t));
        const body = await render(app);
        return { head: titleHead(headTitle ?? title?.('')), body };
    }
    const { id = 'app', setup, progress } = options;
    const { el, page } = readInitialPage(id);
    const initialComponent = await resolveComponent(page.component);
    setup({ el, App, plugin, props: { initialPage: page, initialComponent, resolveComponent, titleCallback: title, progress } });
}
