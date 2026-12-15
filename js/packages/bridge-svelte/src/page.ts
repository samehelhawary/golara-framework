import { readonly, writable, type Readable } from 'svelte/store';
import type { Page } from '@golara/bridge';

const store = writable<Page>({ component: '', props: { errors: {} }, url: '', version: '' });

/** The current page, as a store: $page.props, $page.url. */
export const page: Readable<Page> = readonly(store);

/** The current page store, typed with the page's props. */
export function usePage<Props extends Record<string, unknown> = Record<string, unknown>>(): Readable<Page<Props>> {
    return page as Readable<Page<Props>>;
}

/** @internal Sets the current page. */
export function setPage(p: Page): void {
    store.set(p);
}
