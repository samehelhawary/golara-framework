import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { hasFiles, mergeQuery, Router, toFormData, type Page } from '../src/index';

function page(component: string, url: string, props: Record<string, unknown> = {}): Page {
    return { component, url, version: 'v1', props: { errors: {}, ...props } };
}

function json(p: Page, status = 200): Response {
    return new Response(JSON.stringify(p), { status, headers: { 'X-Bridge': 'true', 'Content-Type': 'application/json' } });
}

class TestRouter extends Router {
    located: string | undefined;
    protected override locate(url: string): void {
        this.located = url;
    }
}

let router: TestRouter;
let fetchMock: ReturnType<typeof vi.fn>;
let swapped: { component: unknown; page: Page; preserveState: boolean }[];

beforeEach(async () => {
    window.history.replaceState(null, '', '/posts');
    fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    window.scrollTo = vi.fn() as unknown as typeof window.scrollTo;
    swapped = [];
    router = new TestRouter();
    await router.init({
        initialPage: page('Posts/Index', '/posts', { posts: [1, 2], count: 2 }),
        resolveComponent: (name) => `component:${name}`,
        swapComponent: (o) => {
            swapped.push(o);
        },
        progress: false,
    });
});

afterEach(() => {
    vi.unstubAllGlobals();
});

function lastRequest(): { url: URL; init: RequestInit; headers: Record<string, string> } {
    const [url, init] = fetchMock.mock.calls.at(-1) as [URL, RequestInit];
    return { url, init, headers: init.headers as Record<string, string> };
}

describe('visits', () => {
    it('sends the protocol headers and shows the page', async () => {
        fetchMock.mockResolvedValue(json(page('Posts/Show', '/posts/1', { post: { id: 1 } })));

        await router.visit('/posts/1');

        const { url, init, headers } = lastRequest();
        expect(url.pathname).toBe('/posts/1');
        expect(init.method).toBe('GET');
        expect(headers['X-Bridge']).toBe('true');
        expect(headers['X-Bridge-Version']).toBe('v1');
        expect(headers['X-Requested-With']).toBe('XMLHttpRequest');
        expect(headers.Accept).toContain('text/html');
        expect(swapped.at(-1)).toMatchObject({ component: 'component:Posts/Show', preserveState: false });
        expect(router.page.component).toBe('Posts/Show');
        expect(location.pathname).toBe('/posts/1');
        expect(window.history.state.page.component).toBe('Posts/Show');
        expect(window.scrollTo).toHaveBeenCalledWith(0, 0);
    });

    it('puts the data of a GET in the query string', async () => {
        fetchMock.mockResolvedValue(json(page('Posts/Index', '/posts?q=go&tags[0]=a')));

        await router.get('/posts', { q: 'go', tags: ['a'], empty: null });

        const { url, init } = lastRequest();
        expect(url.searchParams.get('q')).toBe('go');
        expect(url.searchParams.get('tags[0]')).toBe('a');
        expect(url.searchParams.has('empty')).toBe(false);
        expect(init.body).toBeUndefined();
    });

    it('sends JSON, or multipart with _method when there are files', async () => {
        fetchMock.mockResolvedValue(json(page('Posts/Index', '/posts')));

        await router.post('/posts', { title: 'Hi' });
        let req = lastRequest();
        expect(req.init.method).toBe('POST');
        expect(req.headers['Content-Type']).toBe('application/json');
        expect(JSON.parse(req.init.body as string)).toEqual({ title: 'Hi' });

        fetchMock.mockResolvedValue(json(page('Posts/Index', '/posts')));
        await router.put('/posts/1', { title: 'Hi', cover: new File(['x'], 'a.png'), draft: true });
        req = lastRequest();
        expect(req.init.method).toBe('POST');
        const form = req.init.body as FormData;
        expect(form.get('_method')).toBe('PUT');
        expect(form.get('draft')).toBe('1');
        expect((form.get('cover') as File).name).toBe('a.png');
    });

    it('calls onError with the errors and keeps the state of a form', async () => {
        fetchMock.mockResolvedValue(json(page('Posts/Create', '/posts/create', { errors: { title: 'Required.' } })));
        window.history.replaceState(window.history.state, '', '/posts/create');
        const onError = vi.fn();
        const onSuccess = vi.fn();

        await router.post('/posts', { title: '' }, { onError, onSuccess, preserveScroll: 'errors' });

        expect(onError).toHaveBeenCalledWith({ title: 'Required.' });
        expect(onSuccess).not.toHaveBeenCalled();
        expect(swapped.at(-1)?.preserveState).toBe(true);
        expect(window.scrollTo).not.toHaveBeenCalled();
    });

    it('reads the errors of an error bag', async () => {
        fetchMock.mockResolvedValue(json(page('Posts/Create', '/posts', { errors: { createPost: { title: 'Required.' } } })));
        const onError = vi.fn();

        await router.post('/posts', {}, { errorBag: 'createPost', onError });

        expect(lastRequest().headers['X-Bridge-Error-Bag']).toBe('createPost');
        expect(onError).toHaveBeenCalledWith({ title: 'Required.' });
    });

    it('merges the props of a partial reload', async () => {
        fetchMock.mockResolvedValue(json(page('Posts/Index', '/posts', { count: 3 })));

        await router.reload({ only: ['count'] });

        const { headers } = lastRequest();
        expect(headers['X-Bridge-Partial-Component']).toBe('Posts/Index');
        expect(headers['X-Bridge-Partial-Data']).toBe('count');
        expect(router.page.props).toMatchObject({ posts: [1, 2], count: 3 });
        expect(swapped.at(-1)?.preserveState).toBe(true);
    });

    it('follows X-Bridge-Location on 409', async () => {
        fetchMock.mockResolvedValue(new Response(null, { status: 409, headers: { 'X-Bridge-Location': 'http://localhost/posts' } }));

        await router.visit('/posts');

        expect(router.located).toBe('http://localhost/posts');
        expect(swapped).toHaveLength(0);
    });

    it('shows a response that is not a page in a dialog', async () => {
        fetchMock.mockResolvedValue(new Response('<h1>Server Error</h1>', { status: 500, headers: { 'Content-Type': 'text/html' } }));

        await router.visit('/broken');

        const frame = document.querySelector('[data-bridge-response] iframe') as HTMLIFrameElement;
        expect(frame.srcdoc).toContain('Server Error');
        document.querySelector('[data-bridge-response]')?.remove();
    });

    it('cancels the previous visit', async () => {
        let first: AbortSignal | undefined;
        fetchMock.mockImplementationOnce((_url, init: RequestInit) => {
            first = init.signal!;
            return new Promise((_, reject) => init.signal!.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError'))));
        });
        const onCancel = vi.fn();
        const slow = router.visit('/slow', { onCancel });
        fetchMock.mockResolvedValue(json(page('Posts/Show', '/posts/2')));

        await router.visit('/posts/2');
        await slow;

        expect(first?.aborted).toBe(true);
        expect(onCancel).toHaveBeenCalled();
        expect(router.page.url).toBe('/posts/2');
    });

    it('lets onBefore and before listeners cancel a visit', async () => {
        await router.visit('/x', { onBefore: () => false });
        const off = router.on('before', () => false);
        await router.visit('/y');
        off();
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('restores a page on back and forward without a request', async () => {
        fetchMock.mockResolvedValue(json(page('Posts/Show', '/posts/1')));
        await router.visit('/posts/1');

        window.dispatchEvent(new PopStateEvent('popstate', { state: { page: page('Posts/Index', '/posts'), scroll: { x: 0, y: 40 } } }));
        await new Promise((r) => setTimeout(r, 0));

        expect(router.page.component).toBe('Posts/Index');
        expect(swapped.at(-1)?.component).toBe('component:Posts/Index');
        expect(window.scrollTo).toHaveBeenLastCalledWith(0, 40);
        expect(fetchMock).toHaveBeenCalledTimes(1);
    });
});

describe('data', () => {
    it('detects files', () => {
        expect(hasFiles({ a: { b: [new Blob(['x'])] } })).toBe(true);
        expect(hasFiles({ a: 1, b: 'x' })).toBe(false);
    });

    it('builds FormData with bracket keys', () => {
        const f = toFormData({ user: { name: 'Ann', roles: ['a', 'b'] }, ok: false, none: null });
        expect(f.get('user[name]')).toBe('Ann');
        expect(f.get('user[roles][1]')).toBe('b');
        expect(f.get('ok')).toBe('0');
        expect(f.get('none')).toBe('');
    });

    it('replaces query keys', () => {
        const u = mergeQuery(new URL('http://x/p?page=1&q=a'), { page: 2 });
        expect(u.search).toBe('?q=a&page=2');
    });
});
