// @vitest-environment node
import { createSSRApp, defineComponent, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { expect, it } from 'vitest';
import { createBridgeApp, Head, Link, useForm, usePage, type Page } from '../src/index';

const Layout = defineComponent({
    setup(_, { slots }) {
        const page = usePage<{ app: string }>();
        return () => h('div', [h('nav', page.props.app), slots.default?.()]);
    },
});

const Index = defineComponent({
    layout: Layout,
    props: { posts: { type: Array as () => string[], required: true } },
    setup(props) {
        const form = useForm({ q: '' });
        return () =>
            h('main', [
                h(Head, { title: 'Posts <all>' }),
                h('h1', 'Posts'),
                h('input', { value: form.data.q }),
                h('ul', props.posts.map((p) => h('li', { key: p }, p))),
                h(Link, { href: '/posts/create' }, () => 'New post'),
            ]);
    },
});

const Bare = defineComponent({ inheritAttrs: false, setup: () => () => h('p', 'bare') });

const page = (component: string, app = 'Blog'): Page => ({ component, props: { errors: {}, app, posts: ['a', 'b'] }, url: '/posts', version: 'v1' });

const render = (p: Page) =>
    createBridgeApp({
        page: p,
        render: renderToString,
        title: (t) => (t ? `${t} - Blog` : 'Blog'),
        resolve: async (name) => ({ default: name === 'Posts/Index' ? Index : Bare }),
        setup: ({ App, props, plugin }) => createSSRApp({ render: () => h(App, props) }).use(plugin),
    });

it('renders a page on the server, without a DOM', async () => {
    expect(typeof document).toBe('undefined');
    const { head, body } = await render(page('Posts/Index'));
    expect(head).toEqual(['<title>Posts &lt;all&gt; - Blog</title>']);
    expect(body).toContain('<nav>Blog</nav>');
    expect(body).toContain('<li>a</li><li>b</li>');
    expect(body).toMatch(/<a href="\/posts\/create"[^>]*>New post<\/a>/);
});

it('keeps the pages of concurrent renders apart', async () => {
    const [a, b] = await Promise.all([render(page('Posts/Index', 'One')), render(page('Posts/Index', 'Two'))]);
    expect(a.body).toContain('<nav>One</nav>');
    expect(b.body).toContain('<nav>Two</nav>');
});

it('titles a page without Head with the title callback', async () => {
    expect(await render(page('Bare'))).toEqual({ head: ['<title>Blog</title>'], body: '<p>bare</p>' });
});
