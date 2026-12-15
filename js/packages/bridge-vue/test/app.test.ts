import { createApp, defineComponent, h, nextTick, type App as VueApp } from 'vue';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { createBridgeApp, Head, Link, useForm, usePage, type Page } from '../src/index';

const Layout = defineComponent({
    setup(_, { slots }) {
        const page = usePage<{ app: string }>();
        return () => h('div', [h('nav', { 'data-testid': 'nav' }, page.props.app), slots.default?.()]);
    },
});

const Index = defineComponent({
    layout: Layout,
    props: { posts: { type: Array as () => string[], required: true } },
    setup(props) {
        return () =>
            h('main', [
                h(Head, { title: 'Posts' }),
                h('h1', 'Posts'),
                h('ul', props.posts.map((p) => h('li', { key: p }, p))),
                h(Link, { href: '/posts/create', class: 'new' }, () => 'New post'),
                h(Link, { href: '/logout', method: 'post' }, () => 'Log out'),
            ]);
    },
});

const Create = defineComponent({
    setup() {
        const form = useForm({ title: '' });
        return () =>
            h('form', { onSubmit: (e: Event) => { e.preventDefault(); void form.post('/posts'); } }, [
                h('input', { value: form.data.title, onInput: (e: Event) => (form.data.title = (e.target as HTMLInputElement).value) }),
                form.errors.title ? h('p', { class: 'error' }, form.errors.title) : null,
                h('button', { disabled: form.processing }, 'Save'),
            ]);
    },
});

const pages: Record<string, unknown> = { 'Posts/Index': { default: Index }, 'Posts/Create': Create };

function page(component: string, url: string, props: Record<string, unknown> = {}): Page {
    return { component, url, version: 'v1', props: { errors: {}, app: 'Blog', ...props } };
}

function respond(p: Page) {
    return new Response(JSON.stringify(p), { headers: { 'X-Bridge': 'true' } });
}

let app: VueApp;
let fetchMock: ReturnType<typeof vi.fn>;

async function flush() {
    await new Promise((r) => setTimeout(r, 0));
    await nextTick();
}

beforeEach(async () => {
    window.history.replaceState(null, '', '/posts');
    window.scrollTo = vi.fn() as unknown as typeof window.scrollTo;
    fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    document.body.innerHTML = `<div id="app"></div>`;
    document.getElementById('app')!.dataset.page = JSON.stringify(page('Posts/Index', '/posts', { posts: ['a', 'b'] }));
    await createBridgeApp({
        resolve: (name) => pages[name],
        title: (t) => `${t} - Blog`,
        progress: false,
        setup: ({ el, App, props, plugin }) => {
            app = createApp({ render: () => h(App, props) }).use(plugin);
            app.mount(el);
        },
    });
    await nextTick();
});

afterEach(() => {
    app.unmount();
    vi.unstubAllGlobals();
});

it('renders the server page with its layout and title', () => {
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

    fetchMock.mockResolvedValueOnce(respond(page('Posts/Create', '/posts/create', { errors: { title: 'The title is required.' } })));
    (document.querySelector('form button') as HTMLButtonElement).click();
    await flush();

    const [url, init] = fetchMock.mock.calls[1] as [URL, RequestInit];
    expect(url.pathname).toBe('/posts');
    expect(init.method).toBe('POST');
    expect(document.querySelector('.error')?.textContent).toBe('The title is required.');
    expect(document.querySelector('input')).toBe(input);
});

it('posts with a method link', async () => {
    fetchMock.mockResolvedValueOnce(respond(page('Posts/Index', '/', { posts: [] })));
    (document.querySelector('main > button') as HTMLButtonElement).click();
    await flush();
    expect((fetchMock.mock.calls[0] as [URL, RequestInit])[1].method).toBe('POST');
});
