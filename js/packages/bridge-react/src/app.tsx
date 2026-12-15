import { createContext, useContext, useEffect, useState, type ComponentType, type ReactElement, type ReactNode } from 'react';
import { defaultExport, readInitialPage, router, titleHead, type Page, type ProgressOptions, type RenderResult } from '@golara/bridge';

/** A page component; layout wraps it in a persistent layout: Page.layout = (page) => <Layout>{page}</Layout>. */
export type PageComponent = ComponentType<any> & { layout?: (page: ReactNode) => ReactNode };

/** Resolves a component name to the component or its module. */
export type Resolver = (name: string) => unknown | Promise<unknown>;

/** Builds the document title from a page's title, as Head sets it. */
export type TitleCallback = (title: string) => string;

const PageContext = createContext<Page | null>(null);
const TitleContext = createContext<TitleCallback>((t) => t);
const HeadContext = createContext<((title: string) => void) | null>(null);

/** @internal Where Head reports its title while the server renders the page. */
export function useHeadCollector(): ((title: string) => void) | null {
    return useContext(HeadContext);
}

/** The current page: its component, props, URL and version. */
export function usePage<Props extends Record<string, unknown> = Record<string, unknown>>(): Page<Props> {
    const page = useContext(PageContext);
    if (!page) throw new Error('@golara/bridge-react: usePage must be called inside the Bridge App');
    return page as Page<Props>;
}

/** @internal The title callback of the App, for Head. */
export function useTitleCallback(): TitleCallback {
    return useContext(TitleContext);
}

export interface AppProps {
    initialPage: Page;
    initialComponent: PageComponent;
    resolveComponent: (name: string) => Promise<PageComponent>;
    titleCallback?: TitleCallback;
    progress?: ProgressOptions | false;
}

/** The root component: renders the current page's component with its props. */
export function App({ initialPage, initialComponent, resolveComponent, titleCallback, progress }: AppProps): ReactElement {
    const [current, setCurrent] = useState({ component: initialComponent, page: initialPage, key: 0 });

    useEffect(() => {
        void router.init({
            initialPage,
            resolveComponent,
            progress,
            swapComponent: ({ component, page, preserveState }) => {
                setCurrent((c) => ({
                    component: component as PageComponent,
                    page,
                    key: preserveState && c.component === component ? c.key : c.key + 1,
                }));
            },
        });
        // The router is started once, with the server's page.
    }, []);

    const Component = current.component;
    const child = <Component key={current.key} {...current.page.props} />;
    return (
        <TitleContext.Provider value={titleCallback ?? ((t) => t)}>
            <PageContext.Provider value={current.page}>{Component.layout ? Component.layout(child) : child}</PageContext.Provider>
        </TitleContext.Provider>
    );
}

export interface CreateAppOptions {
    /** The id of the element the root view rendered; "app" by default. */
    id?: string;
    /** Resolves a component name, usually with resolvePageComponent and import.meta.glob. */
    resolve: Resolver;
    /**
     * Mounts the App: hydrateRoot(el, <App {...props} />) when the server rendered the page,
     * createRoot(el).render(<App {...props} />) otherwise. On the server it returns <App {...props} />.
     */
    setup: (options: { el: HTMLElement; App: typeof App; props: AppProps }) => void | ReactElement;
    /** Builds the document title from a Head title. */
    title?: TitleCallback;
    /** The progress bar's options, or false for none. */
    progress?: ProgressOptions | false;
}

export interface ServerAppOptions extends Omit<CreateAppOptions, 'id' | 'setup' | 'progress'> {
    /** The page to render, which the server got. */
    page: Page;
    /** Renders the App to HTML: renderToString from react-dom/server. */
    render: (app: ReactElement) => string | Promise<string>;
    /** Returns the App: <App {...props} />. */
    setup: (options: { App: typeof App; props: AppProps }) => ReactElement;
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
        const app = setup({ App, props: { initialPage: page, initialComponent, resolveComponent, titleCallback: title } });
        const body = await render(<HeadContext.Provider value={(t) => (headTitle = t)}>{app}</HeadContext.Provider>);
        return { head: titleHead(headTitle ?? title?.('')), body };
    }
    const { id = 'app', setup, progress } = options;
    const { el, page } = readInitialPage(id);
    const initialComponent = await resolveComponent(page.component);
    setup({ el, App, props: { initialPage: page, initialComponent, resolveComponent, titleCallback: title, progress } });
}
