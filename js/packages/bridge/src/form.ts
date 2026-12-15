import { router } from './router.js';
import type { Errors, Method, Page, RequestData, VisitOptions } from './types.js';

export type FormFields = Record<string, unknown>;

/** Visit options of a form submission; the callbacks run after the form's own updates. */
export type FormOptions = Omit<VisitOptions, 'method' | 'data'>;

/**
 * The state of a form and its submission: the data, the validation errors, whether it is
 * processing. The framework adapters' useForm wrap it; it notifies its subscribers on
 * every change.
 */
export class Form<T extends FormFields = FormFields> {
    /** The field values. */
    data: T;
    /** The validation errors of the last submission, by field. */
    errors: Errors = {};
    /** Whether a submission is running. */
    processing = false;
    /** Whether the last submission succeeded. */
    wasSuccessful = false;
    /** True for two seconds after a successful submission, for a "Saved." message. */
    recentlySuccessful = false;

    private defaults: T;
    private transformer: (data: T) => RequestData = (d) => d;
    private recentTimer: ReturnType<typeof setTimeout> | undefined;
    private listeners = new Set<() => void>();
    private cancelToken: (() => void) | undefined;

    constructor(initial: T | (() => T)) {
        const data = typeof initial === 'function' ? (initial as () => T)() : initial;
        this.data = clone(data);
        this.defaults = clone(data);
    }

    /** Whether there are errors. */
    get hasErrors(): boolean {
        return Object.keys(this.errors).length > 0;
    }

    /** Whether the data differ from the defaults. */
    get isDirty(): boolean {
        return JSON.stringify(this.data) !== JSON.stringify(this.defaults);
    }

    /** Sets one field, several fields from an object, or the data from a function of the current data. */
    setData<K extends keyof T>(key: K, value: T[K]): this;
    setData(values: Partial<T> | ((data: T) => T)): this;
    setData(key: unknown, value?: unknown): this {
        if (typeof key === 'function') this.data = (key as (d: T) => T)(this.data);
        else if (typeof key === 'object' && key !== null) this.data = { ...this.data, ...(key as Partial<T>) };
        else this.data = { ...this.data, [key as string]: value };
        return this.changed();
    }

    /** Makes the current data (or the values given) the defaults that reset() restores. */
    setDefaults(values?: Partial<T>): this {
        this.defaults = clone(values ? { ...this.defaults, ...values } : this.data);
        return this.changed();
    }

    /** Restores the defaults of the fields given, or of all. */
    reset(...fields: (keyof T)[]): this {
        const defaults = clone(this.defaults);
        if (fields.length === 0) this.data = defaults;
        else {
            const next = { ...this.data };
            for (const f of fields) next[f] = defaults[f];
            this.data = next;
        }
        return this.changed();
    }

    /** Clears the errors of the fields given, or all. */
    clearErrors(...fields: string[]): this {
        if (fields.length === 0) this.errors = {};
        else {
            const next = { ...this.errors };
            for (const f of fields) delete next[f];
            this.errors = next;
        }
        return this.changed();
    }

    /** Sets an error, or several from an object. */
    setError(field: string | Errors, message?: string): this {
        this.errors = typeof field === 'string' ? { ...this.errors, [field]: message ?? '' } : { ...this.errors, ...field };
        return this.changed();
    }

    /** Changes the data before it is sent. */
    transform(fn: (data: T) => RequestData): this {
        this.transformer = fn;
        return this;
    }

    /** Submits the form with method to url. */
    submit(method: Method, url: string | URL, options: FormOptions = {}): Promise<void> {
        let cancelled = false;
        this.cancelToken = () => {
            cancelled = true;
            router.cancel();
        };
        return router.visit(url, {
            preserveState: method !== 'get',
            ...options,
            method,
            data: this.transformer(this.data),
            onStart: (visit) => {
                this.processing = true;
                this.wasSuccessful = false;
                this.recentlySuccessful = false;
                clearTimeout(this.recentTimer);
                this.changed();
                options.onStart?.(visit);
            },
            onSuccess: async (page: Page) => {
                this.errors = {};
                this.wasSuccessful = true;
                this.recentlySuccessful = true;
                this.recentTimer = setTimeout(() => {
                    this.recentlySuccessful = false;
                    this.changed();
                }, 2000);
                this.changed();
                await options.onSuccess?.(page);
            },
            onError: (errors) => {
                this.errors = errors;
                this.changed();
                options.onError?.(errors);
            },
            onCancel: () => options.onCancel?.(),
            onFinish: (visit) => {
                this.processing = false;
                this.cancelToken = undefined;
                this.changed();
                if (!cancelled) options.onFinish?.(visit);
            },
        });
    }

    get(url: string | URL, options?: FormOptions): Promise<void> {
        return this.submit('get', url, options);
    }

    post(url: string | URL, options?: FormOptions): Promise<void> {
        return this.submit('post', url, options);
    }

    put(url: string | URL, options?: FormOptions): Promise<void> {
        return this.submit('put', url, options);
    }

    patch(url: string | URL, options?: FormOptions): Promise<void> {
        return this.submit('patch', url, options);
    }

    delete(url: string | URL, options?: FormOptions): Promise<void> {
        return this.submit('delete', url, options);
    }

    /** Cancels the submission in progress. */
    cancel(): void {
        this.cancelToken?.();
    }

    /** Calls fn on every change; returns a function that stops it. */
    subscribe(fn: () => void): () => void {
        this.listeners.add(fn);
        return () => this.listeners.delete(fn);
    }

    private changed(): this {
        for (const fn of this.listeners) fn();
        return this;
    }
}

/** A deep copy of plain data; Files and Blobs are kept as they are. */
function clone<T>(value: T): T {
    if (Array.isArray(value)) return value.map(clone) as T;
    if (value !== null && typeof value === 'object' && !(value instanceof Blob) && !(value instanceof Date)) {
        const out: Record<string, unknown> = {};
        for (const [k, v] of Object.entries(value)) out[k] = clone(v);
        return out as T;
    }
    return value;
}
