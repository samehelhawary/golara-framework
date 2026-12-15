import { render } from 'svelte/server';
import { expect, it } from 'vitest';
import { createBridgeApp, type Page } from '../src/index';
import Index from './Index.svelte';
import Create from './Create.svelte';

const page = (component: string, title?: string): Page => ({
    component,
    props: { errors: {}, app: 'Blog', posts: ['a', 'b'], ...(title ? { title } : {}) },
    url: '/posts',
    version: 'v1',
});

const ssr = (p: Page) =>
    createBridgeApp({
        page: p,
        render,
        title: (t) => (t ? `${t} - Blog` : 'Blog'),
        resolve: async (name) => ({ default: name === 'Posts/Index' ? Index : Create }),
    });

it('renders a page on the server, without a DOM', async () => {
    expect(typeof document).toBe('undefined');
    const { head, body } = await ssr(page('Posts/Index'));
    expect(head[0]).toBe('<title>Posts - Blog</title>');
    expect(body).toContain('Blog');
    expect(body).toMatch(/<li[^>]*>a<\/li>/);
    expect(body).toMatch(/<a [^>]*href="\/posts\/create"/);
});

it('titles a page without Head with the title callback', async () => {
    const { head, body } = await ssr(page('Posts/Create'));
    expect(head).toEqual(['<title>Blog</title>']);
    expect(body).toContain('<form');
});
