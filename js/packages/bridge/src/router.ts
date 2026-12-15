import { hasFiles, mergeQuery, toFormData } from './data.js';
import { ProgressBar, type ProgressOptions } from './progress.js';
import type {
    ActiveVisit,
    Errors,
    HistoryState,
    Method,
    Page,
    RequestData,
    ResolveComponent,
    SwapComponent,
    VisitOptions,
} from './types.js';

/** The events the router dispatches on document, as "bridge:<name>" CustomEvents. */
export type RouterEvent = 'before' | 'start' | 'success' | 'error' | 'invalid' | 'exception' | 'cancel' | 'finish' | 'navigate';

export interface RouterInit {
    /** The page the server rendered: the root view's data-page. */
    initialPage: Page;
    /** Resolves a component name. */
    resolveComponent: ResolveComponent;
    /** Shows a component: the framework adapter's job. */
    swapComponent: SwapComponent;
    /** The progress bar's options, or false for none. */
    progress?: ProgressOptions | false;
}

/** Reports whether a click on a link should become a visit: a plain left click on a link without target. */
export function shouldIntercept(event: MouseEvent | KeyboardEvent): boolean {
    // event.target, not currentTarget: React delegates events to the root element.
    const target = event.target as Element | null;
    const link = target?.closest?.('a');
    if (link && link.target && link.target !== '_self') return false;
    if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return false;
    return !('button' in event) || event.button === 0;
}

/** The first form errors of a page, or of the error bag. */
export function errorsOf(page: Page, errorBag?: string): Errors {
    const errors = (page.props.errors ?? {}) as Record<string, unknown>;
    if (errorBag) return (errors[errorBag] as Errors | undefined) ?? {};
    return errors as Errors;
}

/** The router: visits, history and the current page. Use the shared instance, router. */
export class Router {
    /** The current page. */
    page!: Page;
    private resolveComponent!: ResolveComponent;
    private swapComponent!: SwapComponent;
    private controller: AbortController | undefined;
    private progress: ProgressBar | null = null;
    private initialized = false;

    /** Starts the router with the server's page; the framework adapters call it. */
    async init({ initialPage, resolveComponent, swapComponent, progress }: RouterInit): Promise<void> {
        this.page = initialPage;
        this.resolveComponent = resolveComponent;
        this.swapComponent = swapComponent;
        this.progress = progress === false ? null : new ProgressBar(progress);
        const url = new URL(initialPage.url, location.href);
        if (location.hash && !url.hash) {
            this.page = { ...initialPage, url: initialPage.url + location.hash };
        }
        window.history.replaceState({ page: this.page } satisfies HistoryState, '', this.page.url);
        if (!this.initialized) {
            this.initialized = true;
            window.history.scrollRestoration = 'manual';
            window.addEventListener('popstate', (event) => void this.restore(event.state as HistoryState | null));
        }
    }

    /** Visits url: the server answers with the next page. */
    async visit(href: string | URL, options: VisitOptions = {}): Promise<void> {
        const method: Method = options.method ?? 'get';
        const data: RequestData = options.data ?? {};
        let url = new URL(href, location.href);
        if (method === 'get') url = mergeQuery(url, data);
        const visit: ActiveVisit = { url, method, data, options };

        if (options.onBefore?.(visit) === false || !this.fire('before', visit, true)) return;
        this.cancel();
        const controller = new AbortController();
        this.controller = controller;
        options.onStart?.(visit);
        this.fire('start', visit);
        this.progress?.start();

        const partial = Boolean(options.only?.length || options.except?.length);
        const headers: Record<string, string> = {
            Accept: 'text/html, application/xhtml+xml',
            'X-Requested-With': 'XMLHttpRequest',
            'X-Bridge': 'true',
            ...(this.page.version ? { 'X-Bridge-Version': this.page.version } : {}),
            ...(partial ? { 'X-Bridge-Partial-Component': this.page.component } : {}),
            ...(options.only?.length ? { 'X-Bridge-Partial-Data': options.only.join(',') } : {}),
            ...(options.except?.length ? { 'X-Bridge-Partial-Except': options.except.join(',') } : {}),
            ...(options.errorBag ? { 'X-Bridge-Error-Bag': options.errorBag } : {}),
            ...options.headers,
        };
        let body: BodyInit | undefined;
        let sendMethod = method.toUpperCase();
        if (method !== 'get') {
            if (data instanceof FormData || options.forceFormData || hasFiles(data)) {
                const form = toFormData(data);
                if (method !== 'post') {
                    // Multipart bodies go with POST; the server reads the method from _method.
                    form.append('_method', sendMethod);
                    sendMethod = 'POST';
                }
                body = form;
            } else {
                headers['Content-Type'] = 'application/json';
                body = JSON.stringify(data);
            }
        }

        try {
            const response = await fetch(url, {
                method: sendMethod,
                headers,
                body,
                credentials: 'same-origin',
                signal: controller.signal,
            });
            const location409 = response.headers.get('X-Bridge-Location');
            if (response.status === 409 && location409) {
                this.locate(location409);
                return;
            }
            if (response.headers.get('X-Bridge') !== 'true') {
                const html = await response.text();
                if (this.fire('invalid', response, true)) showResponse(html);
                return;
            }
            const page = (await response.json()) as Page;
            if (partial && page.component === this.page.component) {
                page.props = { ...this.page.props, ...page.props };
            }
            if (url.hash && !page.url.includes('#')) page.url += url.hash;

            const errors = errorsOf(page, options.errorBag);
            const failed = Object.keys(errors).length > 0;
            const choose = (v: boolean | 'errors' | undefined) => (v === 'errors' ? failed : Boolean(v));
            const sameUrl = new URL(page.url, location.href).href === location.href;
            await this.setPage(page, {
                replace: Boolean(options.replace) || sameUrl,
                preserveState: choose(options.preserveState),
                preserveScroll: choose(options.preserveScroll),
            });
            if (failed) {
                this.fire('error', errors);
                options.onError?.(errors);
            } else {
                this.fire('success', page);
                await options.onSuccess?.(page);
            }
        } catch (error) {
            if (controller.signal.aborted) {
                options.onCancel?.();
                this.fire('cancel', visit);
                return;
            }
            if (this.fire('exception', error, true)) throw error;
        } finally {
            if (this.controller === controller) {
                this.controller = undefined;
                this.progress?.finish();
            }
            options.onFinish?.(visit);
            this.fire('finish', visit);
        }
    }

    /** Shows page: resolves its component, updates the history and the scroll position. */
    async setPage(page: Page, { replace = false, preserveState = false, preserveScroll = false } = {}): Promise<void> {
        const component = await this.resolveComponent(page.component);
        this.saveScroll();
        const state: HistoryState = { page };
        if (replace) window.history.replaceState(state, '', page.url);
        else window.history.pushState(state, '', page.url);
        this.page = page;
        await this.swapComponent({ component, page, preserveState });
        if (!preserveScroll) scrollToTop(page.url);
        this.fire('navigate', page);
    }

    /** Visits the current URL again, keeping the state and scroll position: with only, a partial reload. */
    reload(options: VisitOptions = {}): Promise<void> {
        return this.visit(location.href, { preserveState: true, preserveScroll: true, ...options, method: 'get' });
    }

    get(url: string | URL, data: RequestData = {}, options: VisitOptions = {}): Promise<void> {
        return this.visit(url, { ...options, method: 'get', data });
    }

    post(url: string | URL, data: RequestData = {}, options: VisitOptions = {}): Promise<void> {
        return this.visit(url, { preserveState: true, ...options, method: 'post', data });
    }

    put(url: string | URL, data: RequestData = {}, options: VisitOptions = {}): Promise<void> {
        return this.visit(url, { preserveState: true, ...options, method: 'put', data });
    }

    patch(url: string | URL, data: RequestData = {}, options: VisitOptions = {}): Promise<void> {
        return this.visit(url, { preserveState: true, ...options, method: 'patch', data });
    }

    delete(url: string | URL, options: VisitOptions = {}): Promise<void> {
        return this.visit(url, { ...options, method: 'delete' });
    }

    /** Stops the visit in progress, if any. */
    cancel(): void {
        if (this.controller) {
            this.controller.abort();
            this.controller = undefined;
            this.progress?.finish();
        }
    }

    /** Listens to a router event; returns a function that stops listening. */
    on(event: RouterEvent, callback: (detail: unknown, event: CustomEvent) => boolean | void): () => void {
        const listener = (e: Event) => {
            const ce = e as CustomEvent;
            if (callback(ce.detail, ce) === false && ce.cancelable) ce.preventDefault();
        };
        document.addEventListener(`bridge:${event}`, listener);
        return () => document.removeEventListener(`bridge:${event}`, listener);
    }

    /** Dispatches an event; false when a listener cancelled it. */
    private fire(event: RouterEvent, detail: unknown, cancelable = false): boolean {
        return document.dispatchEvent(new CustomEvent(`bridge:${event}`, { detail, cancelable }));
    }

    /** Back and forward: shows the page of the history entry without a request. */
    private async restore(state: HistoryState | null): Promise<void> {
        if (!state?.page) return;
        this.cancel();
        const component = await this.resolveComponent(state.page.component);
        this.page = state.page;
        await this.swapComponent({ component, page: state.page, preserveState: false });
        window.scrollTo(state.scroll?.x ?? 0, state.scroll?.y ?? 0);
        this.fire('navigate', state.page);
    }

    private saveScroll(): void {
        const state = window.history.state as HistoryState | null;
        if (state?.page) {
            window.history.replaceState({ ...state, scroll: { x: window.scrollX, y: window.scrollY } }, '');
        }
    }

    /** A full page load: the 409 of a new asset version or of bridge.Location. */
    protected locate(url: string): void {
        window.location.href = url;
    }
}

function scrollToTop(url: string): void {
    const hash = new URL(url, location.href).hash.slice(1);
    const target = hash ? document.getElementById(decodeURIComponent(hash)) : null;
    if (target) target.scrollIntoView();
    else window.scrollTo(0, 0);
}

/** Shows a response that is not a page, such as an error page, in a dialog over the application. */
export function showResponse(html: string): void {
    const overlay = document.createElement('div');
    overlay.setAttribute('data-bridge-response', '');
    Object.assign(overlay.style, {
        position: 'fixed',
        inset: '0',
        padding: '40px',
        background: 'rgba(0, 0, 0, 0.6)',
        zIndex: '2147483646',
        boxSizing: 'border-box',
    });
    const frame = document.createElement('iframe');
    Object.assign(frame.style, { width: '100%', height: '100%', border: '0', borderRadius: '6px', background: '#fff' });
    frame.srcdoc = html;
    overlay.appendChild(frame);
    const close = () => {
        overlay.remove();
        document.removeEventListener('keydown', onKey);
    };
    const onKey = (e: KeyboardEvent) => {
        if (e.key === 'Escape') close();
    };
    overlay.addEventListener('click', close);
    document.addEventListener('keydown', onKey);
    document.body.appendChild(overlay);
}

/** The router every adapter and application uses. */
export const router = new Router();
