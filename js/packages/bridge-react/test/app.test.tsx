import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { createBridgeApp, Head, Link, useForm, usePage, type Page, type PageComponent } from '../src/index';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

function Layout({ children }: { children: React.ReactNode }) {
    const page = usePage<{ app: string }>();
    return (
        <div>
            <nav data-testid="nav">{page.props.app}</nav>
            {children}
        </div>
    );
}

const Index: PageComponent = ({ posts }: { posts: string[] }) => (
    <main>
        <Head title="Posts" />
        <h1>Posts</h1>
        <ul>{posts.map((p) => <li key={p}>{p}</li>)}</ul>
        <Link href="/posts/create" className="new">New post</Link>
        <Link href="/logout" method="post">Log out</Link>
    </main>
);
Index.layout = (page) => <Layout>{page}</Layout>;

function Create() {
    const form = useForm({ title: '' });
    return (
        <form
            onSubmit={(e) => {
                e.preventDefault();
                void form.post('/posts');
            }}
        >
            <input value={form.data.title} onChange={(e) => form.setData('title', e.target.value)} />
            {form.errors.title && <p className="error">{form.errors.title}</p>}
            <button disabled={form.processing}>Save</button>
        </form>
    );
}

const pages: Record<string, unknown> = { 'Posts/Index': { default: Index }, 'Posts/Create': Create };

function page(component: string, url: string, props: Record<string, unknown> = {}): Page {
    return { component, url, version: 'v1', props: { errors: {}, app: 'Blog', ...props } };
}

function respond(p: Page) {
    return new Response(JSON.stringify(p), { headers: { 'X-Bridge': 'true' } });
}

let root: Root;
let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(async () => {
    window.history.replaceState(null, '', '/posts');
    window.scrollTo = vi.fn() as unknown as typeof window.scrollTo;
    fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    document.body.innerHTML = `<div id="app"></div>`;
    document.getElementById('app')!.dataset.page = JSON.stringify(page('Posts/Index', '/posts', { posts: ['a', 'b'] }));
    await act(async () => {
        await createBridgeApp({
            resolve: (name) => pages[name],
            title: (t) => `${t} - Blog`,
            progress: false,
            setup: ({ el, App, props }) => {
                root = createRoot(el);
                root.render(<App {...props} />);
            },
        });
    });
});

afterEach(() => {
    act(() => root.unmount());
    vi.unstubAllGlobals();
});

async function flush() {
    await act(async () => {
        await new Promise((r) => setTimeout(r, 0));
    });
}

it('renders the server page with its layout and title', () => {
    expect(document.querySelector('h1')?.textContent).toBe('Posts');
    expect(document.querySelectorAll('li')).toHaveLength(2);
    expect(document.querySelector('[data-testid=nav]')?.textContent).toBe('Blog');
    expect(document.title).toBe('Posts - Blog');
    expect(document.querySelector('a.new')?.getAttribute('href')).toBe('/posts/create');
    expect(document.querySelector('button')?.textContent).toBe('Log out');
});

it('visits a link, then submits a form and shows its errors', async () => {
    fetchMock.mockResolvedValueOnce(respond(page('Posts/Create', '/posts/create')));
    await act(async () => {
        (document.querySelector('a.new') as HTMLAnchorElement).click();
    });
    await flush();
    expect(location.pathname).toBe('/posts/create');
    const input = document.querySelector('input')!;

    fetchMock.mockResolvedValueOnce(respond(page('Posts/Create', '/posts/create', { errors: { title: 'The title is required.' } })));
    await act(async () => {
        (document.querySelector('form button') as HTMLButtonElement).click();
    });
    await flush();

    const [url, init] = fetchMock.mock.calls[1] as [URL, RequestInit];
    expect(url.pathname).toBe('/posts');
    expect(init.method).toBe('POST');
    expect(document.querySelector('.error')?.textContent).toBe('The title is required.');
    expect(document.querySelector('input')).toBe(input); // the state was kept
});

it('posts with a method link', async () => {
    fetchMock.mockResolvedValueOnce(respond(page('Posts/Index', '/', { posts: [] })));
    await act(async () => {
        (document.querySelector('main > button') as HTMLButtonElement).click();
    });
    await flush();
    expect((fetchMock.mock.calls[0] as [URL, RequestInit])[1].method).toBe('POST');
});

it('leaves clicks with a modifier key and links with a target to the browser', async () => {
    root.render(
        <div>
            <Link href="/a" target="_blank" className="blank"><span>New tab</span></Link>
            <Link href="/b" className="b">B</Link>
        </div>,
    );
    await flush();
    const blank = new MouseEvent('click', { bubbles: true, cancelable: true });
    document.querySelector('a.blank span')!.dispatchEvent(blank);
    const ctrl = new MouseEvent('click', { bubbles: true, cancelable: true, ctrlKey: true });
    document.querySelector('a.b')!.dispatchEvent(ctrl);
    await flush();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(blank.defaultPrevented || ctrl.defaultPrevented).toBe(false);
});
