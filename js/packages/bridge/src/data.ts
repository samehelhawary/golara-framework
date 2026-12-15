import type { RequestData } from './types.js';

/** Reports whether data holds a File, Blob or FileList, at any depth. */
export function hasFiles(data: unknown): boolean {
    if (typeof File !== 'undefined' && data instanceof File) return true;
    if (typeof Blob !== 'undefined' && data instanceof Blob) return true;
    if (typeof FileList !== 'undefined' && data instanceof FileList) return data.length > 0;
    if (data instanceof FormData) {
        for (const [, v] of data) if (typeof v !== 'string') return true;
        return false;
    }
    if (Array.isArray(data)) return data.some(hasFiles);
    if (data !== null && typeof data === 'object') return Object.values(data).some(hasFiles);
    return false;
}

/** Converts an object to FormData with bracket keys: a[b][0]=c. */
export function toFormData(data: RequestData, form = new FormData(), prefix = ''): FormData {
    if (data instanceof FormData) return data;
    for (const [key, value] of Object.entries(data)) {
        append(form, prefix ? `${prefix}[${key}]` : key, value);
    }
    return form;
}

function append(form: FormData, key: string, value: unknown): void {
    if (value === undefined) return;
    if (value === null) {
        form.append(key, '');
    } else if (typeof value === 'boolean') {
        form.append(key, value ? '1' : '0');
    } else if (value instanceof Blob) {
        form.append(key, value);
    } else if (typeof FileList !== 'undefined' && value instanceof FileList) {
        Array.from(value).forEach((f, i) => form.append(`${key}[${i}]`, f));
    } else if (value instanceof Date) {
        form.append(key, value.toISOString());
    } else if (Array.isArray(value)) {
        value.forEach((v, i) => append(form, `${key}[${i}]`, v));
    } else if (typeof value === 'object') {
        toFormData(value as Record<string, unknown>, form, key);
    } else {
        form.append(key, String(value));
    }
}

/** Adds data to the query string of url, with bracket keys, replacing the keys it sets. */
export function mergeQuery(url: URL, data: RequestData): URL {
    const out = new URL(url.href);
    const pairs: [string, string][] = [];
    if (data instanceof FormData) {
        for (const [k, v] of data) if (typeof v === 'string') pairs.push([k, v]);
    } else {
        for (const [k, v] of Object.entries(data)) flatten(pairs, k, v);
    }
    for (const [k] of pairs) out.searchParams.delete(k);
    for (const [k, v] of pairs) out.searchParams.append(k, v);
    return out;
}

function flatten(pairs: [string, string][], key: string, value: unknown): void {
    if (value === undefined || value === null) return;
    if (Array.isArray(value)) {
        value.forEach((v, i) => flatten(pairs, `${key}[${i}]`, v));
    } else if (typeof value === 'object' && !(value instanceof Date)) {
        for (const [k, v] of Object.entries(value)) flatten(pairs, `${key}[${k}]`, v);
    } else if (typeof value === 'boolean') {
        pairs.push([key, value ? '1' : '0']);
    } else {
        pairs.push([key, value instanceof Date ? value.toISOString() : String(value)]);
    }
}
