import { describe, expect, it, vi } from 'vitest';
import { escapeHtml, handler, titleHead } from '../src/server.js';

function request(method: string, url: string, body = '') {
    const listeners: Record<string, (x?: unknown) => void> = {};
    const req = {
        method,
        url,
        on(event: string, l: (x?: unknown) => void) {
            listeners[event] = l;
            if (event === 'end') {
                queueMicrotask(() => {
                    if (body) listeners.data?.(new TextEncoder().encode(body));
                    listeners.end?.();
                });
            }
        },
    };
    const res = { status: 0, body: '', writeHead(s: number) { this.status = s; }, end(b?: string, done?: () => void) { this.body = b ?? ''; done?.(); } };
    return { req, res };
}

const page = { component: 'Posts/Index', props: { errors: {}, title: 'Posts' }, url: '/posts', version: 'v1' };

describe('the SSR server', () => {
    it('renders a posted page', async () => {
        const render = vi.fn((p) => ({ head: titleHead(p.props.title), body: `<h1>${p.component}</h1>` }));
        const { req, res } = request('POST', '/render', JSON.stringify(page));
        await handler(render)(req as never, res as never);
        expect(res.status).toBe(200);
        expect(JSON.parse(res.body)).toEqual({ head: ['<title>Posts</title>'], body: '<h1>Posts/Index</h1>' });
        expect(render).toHaveBeenCalledWith(page);
    });

    it('answers 500 when the render fails', async () => {
        const onError = vi.fn();
        const { req, res } = request('POST', '/render', JSON.stringify(page));
        await handler(() => { throw new ReferenceError('window is not defined'); }, { onError })(req as never, res as never);
        expect(res.status).toBe(500);
        expect(JSON.parse(res.body).error).toBe('ReferenceError: window is not defined');
        expect(onError).toHaveBeenCalledOnce();
    });

    it('rejects a body that is not a page', async () => {
        const { req, res } = request('POST', '/render', '{"x":1}');
        await handler(() => ({ head: [], body: '' }), { onError: () => {} })(req as never, res as never);
        expect(res.status).toBe(500);
    });

    it('has health, shutdown, and nothing else', async () => {
        const shutdown = vi.fn();
        const h = handler(() => ({ head: [], body: '' }), { shutdown });
        for (const [method, url, status] of [['GET', '/health', 200], ['GET', '/render', 405], ['GET', '/nope', 404], ['GET', '/shutdown', 200]] as const) {
            const { req, res } = request(method, url);
            await h(req as never, res as never);
            expect(res.status, url).toBe(status);
        }
        expect(shutdown).toHaveBeenCalledOnce();
    });

    it('escapes titles', () => {
        expect(escapeHtml(`<a href="x">&'`)).toBe('&lt;a href=&quot;x&quot;&gt;&amp;&#39;');
        expect(titleHead(undefined)).toEqual([]);
    });
});
