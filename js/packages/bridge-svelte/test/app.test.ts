import { flushSync, tick } from 'svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { createBridgeApp, type Page } from '../src/index';
import Create from './Create.svelte';
import Index from './Index.svelte';

const pages: Record<string, unknown> = { 'Posts/Index': { default: Index }, 'Posts/Create': Create };

function page(component: string, url: string, props: Record<string, unknown> = {}): Page {
    return { component, url, version: 'v1', props: { errors: {}, app: 'Blog', ...props } };
}

function respond(p: Page) {
    return new Response(JSON.stringify(p), { headers: { 'X-Bridge': 'true' } });
}

let fetchMock: ReturnType<typeof vi.fn>;

async function flush() {
    await new Promise((r) => setTimeout(r, 0));
    flushSync();
    await tick();
}

beforeEach(async () => {
    window.history.replaceState(null, '', '/posts');
    window.scrollTo = vi.fn() as unknown as typeof window.scrollTo;
    fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    document.head.innerHTML = '<title>Blog</title>'; // the root view's title
    document.body.innerHTML = `<div id="app"></div>`;
    document.getElementById('app')!.dataset.page = JSON.stringify(page('Posts/Index', '/posts', { posts: ['a', 'b'] }));
    await createBridgeApp({ resolve: (name) => pages[name], title: (t) => `${t} - Blog`, progress: false });
    flushSync();
});

afterEach(() => vi.unstubAllGlobals());

it('renders the server page and its title', () => {
    expect(document.querySelector('h1')?.textContent).toBe('Posts');
    expect(document.querySelectorAll('li')).toHaveLength(2);
    expect(document.querySelector('[data-testid=nav]')?.textContent).toBe('Blog');
    expect(document.title).toBe('Posts - Blog');
    expect(document.querySelector('a.new')?.getAttribute('href')).toBe('/posts/create');
});

it('visits a link, then submits a form and shows its errors', async () => {
    fetchMock.mockResolvedValueOnce(respond(page('Posts/Create', '/posts/create')));
    (document.querySelector('a.new') as HTMLAnchorElement).click();
    await flush();
    expect(location.pathname).toBe('/posts/create');
    const input = document.querySelector('input')!;
    input.value = 'Hello';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();

    fetchMock.mockResolvedValueOnce(respond(page('Posts/Create', '/posts/create', { errors: { title: 'Too short.' } })));
    (document.querySelector('form button') as HTMLButtonElement).click();
    await flush();

    const [url, init] = fetchMock.mock.calls[1] as [URL, RequestInit];
    expect(url.pathname).toBe('/posts');
    expect(JSON.parse(init.body as string)).toEqual({ title: 'Hello' });
    expect(document.querySelector('.error')?.textContent).toBe('Too short.');
    expect(document.querySelector('input')).toBe(input);
});

it('posts with a method link', async () => {
    fetchMock.mockResolvedValueOnce(respond(page('Posts/Index', '/', { posts: [] })));
    (document.querySelector('main > button') as HTMLButtonElement).click();
    await flush();
    expect((fetchMock.mock.calls[0] as [URL, RequestInit])[1].method).toBe('POST');
});
