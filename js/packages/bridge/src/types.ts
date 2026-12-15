/** The props every page has: the validation errors of the last form. */
export type Errors = Record<string, string>;

/** The props of a page. */
export type PageProps = Record<string, unknown> & { errors: Errors | Record<string, Errors> };

/** The page object of the protocol: what the server sends for a visit. */
export interface Page<Props extends Record<string, unknown> = Record<string, unknown>> {
    /** The component name, such as "Posts/Show". */
    component: string;
    /** The component's props, with errors. */
    props: Props & { errors: Errors };
    /** The page's path and query string. */
    url: string;
    /** The asset version. */
    version: string;
}

export type Method = 'get' | 'post' | 'put' | 'patch' | 'delete';

/** Form data: a plain object (sent as JSON, or as multipart when it holds files) or FormData. */
export type RequestData = Record<string, unknown> | FormData;

/** The visit the callbacks receive. */
export interface ActiveVisit {
    url: URL;
    method: Method;
    data: RequestData;
    options: VisitOptions;
}

export interface VisitOptions {
    /** The HTTP method; "get" by default. */
    method?: Method;
    /** The data: the query string of a GET, the body of the others. */
    data?: RequestData;
    /** Replace the current history entry instead of adding one. */
    replace?: boolean;
    /** Keep the page component's local state: true, or "errors" to keep it only when the response has errors. */
    preserveState?: boolean | 'errors';
    /** Keep the scroll position: true, or "errors". */
    preserveScroll?: boolean | 'errors';
    /** A partial reload: only these props (and the server's Always ones). */
    only?: string[];
    /** A partial reload: all props but these. */
    except?: string[];
    /** More request headers. */
    headers?: Record<string, string>;
    /** The error bag of the form, for a page with several forms. */
    errorBag?: string;
    /** Send a plain object as multipart/form-data even without files. */
    forceFormData?: boolean;
    /** Called before the visit; returning false cancels it. */
    onBefore?: (visit: ActiveVisit) => boolean | void;
    /** Called when the request starts. */
    onStart?: (visit: ActiveVisit) => void;
    /** Called with the new page when it has no errors. */
    onSuccess?: (page: Page) => void | Promise<void>;
    /** Called with the errors when the new page has some. */
    onError?: (errors: Errors) => void;
    /** Called when a newer visit or cancel() stops this one. */
    onCancel?: () => void;
    /** Called when the visit ends, whatever happened. */
    onFinish?: (visit: ActiveVisit) => void;
}

/** What a framework adapter does to show a page. */
export type SwapComponent = (options: { component: unknown; page: Page; preserveState: boolean }) => void | Promise<void>;

/** Resolves a component name to the component, or to a module whose default export it is. */
export type ResolveComponent = (name: string) => unknown | Promise<unknown>;

/** The state the router keeps in history entries. */
export interface HistoryState {
    page: Page;
    scroll?: { x: number; y: number };
}
