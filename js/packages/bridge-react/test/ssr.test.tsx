// @vitest-environment node
import { renderToString } from 'react-dom/server';
import { expect, it } from 'vitest';
import { createBridgeApp, Head, Link, useForm, usePage, type Page, type PageComponent } from '../src/index';

function Layout({ children }: { children: React.ReactNode }) {
    const page = usePage<{ app: string }>();
    return (
        <div>
            <nav>{page.props.app}</nav>
            {children}
        </div>
    );
}

const Index: PageComponent = ({ posts }: { posts: string[] }) => {
    const form = useForm({ q: '' });
    return (
        <main>
            <Head title="Posts <all>" />
            <h1>Posts</h1>
            <input defaultValue={form.data.q} />
            <ul>{posts.map((p) => <li key={p}>{p}</li>)}</ul>
            <Link href="/posts/create">New post</Link>
        </main>
    );
};
Index.layout = (page) => <Layout>{page}</Layout>;

const Bare: PageComponent = () => <p>bare</p>;

const page = (component: string): Page => ({
    component,
    props: { errors: {}, app: 'Blog', posts: ['a', 'b'] },
    url: '/posts',
    version: 'v1',
});

const render = (p: Page) =>
    createBridgeApp({
        page: p,
        render: renderToString,
        title: (t) => (t ? `${t} - Blog` : 'Blog'),
        resolve: async (name) => ({ default: name === 'Posts/Index' ? Index : Bare }),
        setup: ({ App, props }) => <App {...props} />,
    });

it('renders a page on the server, without a DOM', async () => {
    expect(typeof document).toBe('undefined');
    const { head, body } = await render(page('Posts/Index'));
    expect(head).toEqual(['<title>Posts &lt;all&gt; - Blog</title>']);
    expect(body).toContain('<nav>Blog</nav>');
    expect(body).toContain('<li>a</li><li>b</li>');
    expect(body).toMatch(/<a href="\/posts\/create"[^>]*>New post<\/a>/);
});

it('titles a page without Head with the title callback', async () => {
    expect(await render(page('Bare'))).toEqual({ head: ['<title>Blog</title>'], body: '<p>bare</p>' });
});
