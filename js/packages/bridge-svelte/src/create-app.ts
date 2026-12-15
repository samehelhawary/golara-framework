import { hydrate, mount, type Component } from 'svelte';
import { defaultExport, readInitialPage, titleHead, type Page, type ProgressOptions, type RenderResult } from '@golara/bridge';
import App from './App.svelte';
import { setTitleCallback, type TitleCallback } from './title.js';

export interface AppProps {
    initialPage: Page;
    initialComponent: Component<any>;
    resolveComponent: (name: string) => Promise<Component<any>>;
    progress?: ProgressOptions | false;
    /** @internal On the server: receives the title of the page's Head. */
    collectHead?: (title: string) => void;
}

export interface CreateAppOptions {
    /** The id of the element the root view rendered; "app" by default. */
    id?: string;
    /** Resolves a component name, usually with resolvePageComponent and import.meta.glob. */
    resolve: (name: string) => unknown | Promise<unknown>;
    /** Mounts the App; when left out, hydrate(App, { target: el, props }) when the server rendered the page, mount otherwise. */
    setup?: (options: { el: HTMLElement; App: typeof App; props: AppProps }) => void;
    /** Builds the document title from a Head title. */
    title?: TitleCallback;
    /** The progress bar's options, or false for none. */
    progress?: ProgressOptions | false;
}

export interface ServerAppOptions extends Omit<CreateAppOptions, 'id' | 'setup' | 'progress'> {
    /** The page to render, which the server got. */
    page: Page;
    /** Renders the App to HTML: render from svelte/server. */
    render: (component: typeof App, options: { props: AppProps }) => { head: string; body: string };
}

/**
 * Starts a Bridge application: reads the server's page, resolves its component and mounts the App.
 * Given a page and render, as in the server-side rendering bundle, it renders the page instead,
 * for createServer: its HTML, and its title and <svelte:head> elements as the head.
 */
export async function createBridgeApp(options: ServerAppOptions): Promise<RenderResult>;
export async function createBridgeApp(options: CreateAppOptions): Promise<void>;
export async function createBridgeApp(options: CreateAppOptions | ServerAppOptions): Promise<void | RenderResult> {
    const { resolve, title } = options;
    if (title) setTitleCallback(title);
    const resolveComponent = async (name: string) => defaultExport<Component<any>>(await resolve(name));
    if ('page' in options) {
        const { page, render } = options;
        const initialComponent = await resolveComponent(page.component);
        let headTitle: string | undefined;
        const collectHead = (t: string) => (headTitle = t);
        const { head, body } = render(App, { props: { initialPage: page, initialComponent, resolveComponent, collectHead } });
        return { head: [...titleHead(headTitle ?? title?.('')), ...(head.trim() ? [head.trim()] : [])], body };
    }
    const { id = 'app', setup, progress } = options;
    const { el, page } = readInitialPage(id);
    const initialComponent = await resolveComponent(page.component);
    const props: AppProps = { initialPage: page, initialComponent, resolveComponent, progress };
    if (setup) setup({ el, App, props });
    else (el.hasChildNodes() ? hydrate : mount)(App, { target: el, props });
}
