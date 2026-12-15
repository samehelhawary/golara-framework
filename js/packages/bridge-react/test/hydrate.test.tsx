import { act } from 'react';
import { hydrateRoot } from 'react-dom/client';
import { renderToString } from 'react-dom/server';
import { expect, it, vi } from 'vitest';
import { createBridgeApp, Head, Link, usePage, type Page, type PageComponent } from '../src/index';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const Index: PageComponent = () => {
    const page = usePage<{ app: string }>();
    return (
        <main>
            <Head title="Posts" />
            <h1>{page.props.app}</h1>
            <Link href="/posts/create">New post</Link>
        </main>
    );
};

const page: Page = { component: 'Posts/Index', props: { errors: {}, app: 'Blog' }, url: '/posts', version: 'v1' };
const title = (t: string) => `${t} - Blog`;
const resolve = async () => Index;

it('hydrates the page the server rendered', async () => {
    const { body } = await createBridgeApp({ page, render: renderToString, title, resolve, setup: ({ App, props }) => <App {...props} /> });
    document.body.innerHTML = `<div id="app" data-page='${JSON.stringify(page)}'>${body}</div>`;
    const errors = vi.spyOn(console, 'error');

    let hydrated = false;
    await act(async () => {
        await createBridgeApp({
            title,
            resolve,
            setup: ({ el, App, props }) => {
                hydrated = el.hasChildNodes();
                hydrateRoot(el, <App {...props} />);
            },
        });
    });

    expect(hydrated).toBe(true);
    expect(errors).not.toHaveBeenCalled();
    expect(document.querySelector('h1')?.textContent).toBe('Blog');
    expect(document.title).toBe('Posts - Blog');
    errors.mockRestore();
});
