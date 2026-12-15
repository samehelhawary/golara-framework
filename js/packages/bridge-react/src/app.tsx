import { createContext, useContext, useEffect, useState, type ComponentType, type ReactElement, type ReactNode } from 'react';
import { defaultExport, readInitialPage, router, type Page, type ProgressOptions } from '@golara/bridge';

/** A page component; layout wraps it in a persistent layout: Page.layout = (page) => <Layout>{page}</Layout>. */
export type PageComponent = ComponentType<any> & { layout?: (page: ReactNode) => ReactNode };

/** Resolves a component name to the component or its module. */
export type Resolver = (name: string) => unknown | Promise<unknown>;

/** Builds the document title from a page's title, as Head sets it. */
export type TitleCallback = (title: string) => string;

const PageContext = createContext<Page | null>(null);
const TitleContext = createContext<TitleCallback>((t) => t);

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
    /** Mounts the App: createRoot(el).render(<App {...props} />). */
    setup: (options: { el: HTMLElement; App: typeof App; props: AppProps }) => void;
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
    setup({ el, App, props: { initialPage: page, initialComponent, resolveComponent, titleCallback: title, progress } });
}
