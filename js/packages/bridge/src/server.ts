/**
 * The server-side rendering server: a Node HTTP server that renders the
 * first visit of a page for the Golara application. The application
 * posts the page to /render and prints the head and body it gets back;
 * "golara bridge:start-ssr" runs the bundle that calls createServer, and
 * "golara bridge:stop-ssr" calls /shutdown.
 *
 *     createServer((page) => createBridgeApp({ page, render: renderToString, ... }))
 */
import type { Page } from './types.js';

export { escapeHtml, titleHead } from './head.js';

import type { RenderResult } from './head.js';

export type { RenderResult };

/** Renders a page on the server. */
export type Render = (page: Page) => RenderResult | Promise<RenderResult>;

export interface ServerOptions {
    /** The port; BRIDGE_SSR_PORT or 13714 by default. */
    port?: number;
    /** The interface; BRIDGE_SSR_HOST or 127.0.0.1 by default, so only the application reaches the server. */
    host?: string;
    /** Receives the errors of the renders, which the application falls back from; console.error by default. */
    onError?: (error: unknown, page: Page | undefined) => void;
}

/** The default port, which the Golara application posts to by default. */
export const DEFAULT_PORT = 13714;

/** The largest page the server reads. */
const MAX_BODY = 16 << 20;

// The parts of node:http the server uses: the package does not depend on
// Node's types.
interface IncomingMessage {
    method?: string;
    url?: string;
    on(event: 'data', listener: (chunk: Uint8Array) => void): void;
    on(event: 'end' | 'error', listener: (error?: unknown) => void): void;
}
interface ServerResponse {
    writeHead(status: number, headers: Record<string, string>): void;
    end(body?: string, callback?: () => void): void;
}
interface HttpServer {
    listen(port: number, host: string, callback: () => void): void;
    on(event: 'error', listener: (error: unknown) => void): void;
}
interface Http {
    createServer(handler: (req: IncomingMessage, res: ServerResponse) => void): HttpServer;
}
interface NodeProcess {
    env: Record<string, string | undefined>;
    exit(code?: number): never;
    on(signal: string, listener: () => void): void;
}

/** Reads a request's body, at most MAX_BODY bytes. */
function readBody(req: IncomingMessage): Promise<string> {
    return new Promise((resolve, reject) => {
        const chunks: Uint8Array[] = [];
        let size = 0;
        req.on('data', (chunk) => {
            size += chunk.length;
            if (size > MAX_BODY) reject(new Error('the page is larger than 16 MiB'));
            else chunks.push(chunk);
        });
        req.on('end', () => {
            const all = new Uint8Array(size);
            let at = 0;
            for (const c of chunks) {
                all.set(c, at);
                at += c.length;
            }
            resolve(new TextDecoder().decode(all));
        });
        req.on('error', reject);
    });
}

function send(res: ServerResponse, status: number, body: unknown, done?: () => void): void {
    res.writeHead(status, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(body), done);
}

/** Answers the server's requests: POST /render, GET /health and GET /shutdown. */
export function handler(
    render: Render,
    { onError = (e) => console.error(e), shutdown }: { onError?: ServerOptions['onError']; shutdown?: () => void } = {},
): (req: IncomingMessage, res: ServerResponse) => Promise<void> {
    return async (req, res) => {
        const path = (req.url ?? '/').split('?')[0];
        if (path === '/health') return send(res, 200, { status: 'OK' });
        if (path === '/shutdown') return send(res, 200, { status: 'stopping' }, shutdown);
        if (path !== '/render') return send(res, 404, { error: 'not found' });
        if (req.method !== 'POST') return send(res, 405, { error: 'POST a page to /render' });
        let page: Page | undefined;
        try {
            page = JSON.parse(await readBody(req)) as Page;
            if (!page || typeof page.component !== 'string') throw new Error('the body is not a page');
            const { head, body } = await render(page);
            send(res, 200, { head, body });
        } catch (error) {
            onError(error, page);
            send(res, 500, { error: error instanceof Error ? `${error.name}: ${error.message}` : String(error) });
        }
    };
}

/** Starts the server-side rendering server with render, on BRIDGE_SSR_PORT or 13714. */
export async function createServer(render: Render, options: ServerOptions = {}): Promise<void> {
    const proc = (globalThis as unknown as { process: NodeProcess }).process;
    const http = (await import('node:http' as string)) as Http;
    const port = options.port ?? (Number(proc.env.BRIDGE_SSR_PORT) || DEFAULT_PORT);
    const host = options.host ?? proc.env.BRIDGE_SSR_HOST ?? '127.0.0.1';
    // The application keeps its connections open: exit without waiting for them.
    const stop = () => proc.exit(0);
    const server = http.createServer(handler(render, { onError: options.onError, shutdown: stop }));
    server.on('error', (error) => {
        console.error(error);
        proc.exit(1);
    });
    for (const signal of ['SIGINT', 'SIGTERM']) proc.on(signal, stop);
    server.listen(port, host, () => console.log(`Golara Bridge SSR server started on http://${host}:${port}`));
}
