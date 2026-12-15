import { createSSRApp, defineComponent, h, nextTick } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { expect, it, vi } from 'vitest';
import { createBridgeApp, Head, Link, usePage, type Page } from '../src/index';

const Index = defineComponent({
    setup() {
        const page = usePage<{ app: string }>();
        return () => h('main', [h(Head, { title: 'Posts' }), h('h1', page.props.app), h(Link, { href: '/posts/create' }, () => 'New post')]);
    },
});

const page: Page = { component: 'Posts/Index', props: { errors: {}, app: 'Blog' }, url: '/posts', version: 'v1' };
const title = (t: string) => `${t} - Blog`;
const resolve = async () => Index;

it('hydrates the page the server rendered', async () => {
    const { body } = await createBridgeApp({
        page,
        render: renderToString,
        title,
        resolve,
        setup: ({ App, props, plugin }) => createSSRApp({ render: () => h(App, props) }).use(plugin),
    });
    document.body.innerHTML = `<div id="app" data-page='${JSON.stringify(page)}'>${body}</div>`;
    const warn = vi.spyOn(console, 'warn');
    const error = vi.spyOn(console, 'error');

    let hydrated = false;
    await createBridgeApp({
        title,
        resolve,
        setup: ({ el, App, props, plugin }) => {
            hydrated = el.hasChildNodes();
            createSSRApp({ render: () => h(App, props) }).use(plugin).mount(el);
        },
    });
    await nextTick();

    expect(hydrated).toBe(true);
    expect(warn).not.toHaveBeenCalled();
    expect(error).not.toHaveBeenCalled();
    expect(document.querySelector('h1')?.textContent).toBe('Blog');
    expect(document.title).toBe('Posts - Blog');
});
