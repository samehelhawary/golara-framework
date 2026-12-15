import { mount, type Component } from 'svelte';
import { defaultExport, readInitialPage, type Page, type ProgressOptions } from '@golara/bridge';
import App from './App.svelte';
import { setTitleCallback, type TitleCallback } from './title.js';

export interface AppProps {
    initialPage: Page;
    initialComponent: Component<any>;
    resolveComponent: (name: string) => Promise<Component<any>>;
    progress?: ProgressOptions | false;
}

export interface CreateAppOptions {
    /** The id of the element the root view rendered; "app" by default. */
    id?: string;
    /** Resolves a component name, usually with resolvePageComponent and import.meta.glob. */
    resolve: (name: string) => unknown | Promise<unknown>;
    /** Mounts the App; mount(App, { target: el, props }) when left out. */
    setup?: (options: { el: HTMLElement; App: typeof App; props: AppProps }) => void;
    /** Builds the document title from a Head title. */
    title?: TitleCallback;
    /** The progress bar's options, or false for none. */
    progress?: ProgressOptions | false;
}

/** Starts a Bridge application: reads the server's page, resolves its component and mounts the App. */
export async function createBridgeApp({ id = 'app', resolve, setup, title, progress }: CreateAppOptions): Promise<void> {
    const { el, page } = readInitialPage(id);
    if (title) setTitleCallback(title);
    const resolveComponent = async (name: string) => defaultExport<Component<any>>(await resolve(name));
    const initialComponent = await resolveComponent(page.component);
    const props: AppProps = { initialPage: page, initialComponent, resolveComponent, progress };
    if (setup) setup({ el, App, props });
    else mount(App, { target: el, props });
}
