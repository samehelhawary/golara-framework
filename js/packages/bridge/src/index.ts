export { router, Router, shouldIntercept, errorsOf, showResponse, type RouterEvent, type RouterInit } from './router.js';
export { hasFiles, toFormData, mergeQuery } from './data.js';
export { ProgressBar, type ProgressOptions } from './progress.js';
export { escapeHtml, titleHead, type RenderResult } from './head.js';
export type {
    ActiveVisit,
    Errors,
    HistoryState,
    Method,
    Page,
    PageProps,
    RequestData,
    ResolveComponent,
    SwapComponent,
    VisitOptions,
} from './types.js';
import type { Page } from './types.js';

/** Reads the page the root view printed in the data-page attribute of the element with the id. */
export function readInitialPage(id = 'app'): { el: HTMLElement; page: Page } {
    const el = document.getElementById(id);
    if (!el || !el.dataset.page) {
        throw new Error(`@golara/bridge: no element #${id} with a data-page attribute; is the root view rendered?`);
    }
    return { el, page: JSON.parse(el.dataset.page) as Page };
}

/**
 * Resolves a page component from Vite's import.meta.glob:
 *
 *     resolve: (name) => resolvePageComponent(`./Pages/${name}.jsx`, import.meta.glob('./Pages/**\/*.jsx'))
 */
export async function resolvePageComponent<T>(
    path: string,
    pages: Record<string, T | (() => Promise<T>)>,
): Promise<T> {
    const page = pages[path];
    if (page === undefined) throw new Error(`@golara/bridge: page not found: ${path}`);
    return typeof page === 'function' ? (page as () => Promise<T>)() : page;
}

/** Unwraps a module's default export, as resolvers often return modules. */
export function defaultExport<T>(module: unknown): T {
    if (module !== null && typeof module === 'object' && 'default' in module) {
        return (module as { default: T }).default;
    }
    return module as T;
}
export { Form, type FormFields, type FormOptions } from './form.js';
