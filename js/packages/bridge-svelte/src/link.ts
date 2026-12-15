import { router, shouldIntercept, type Method, type RequestData, type VisitOptions } from '@golara/bridge';

export type LinkOptions = Omit<VisitOptions, 'method' | 'data'> & {
    /** The URL; the element's href by default. */
    href?: string;
    method?: Method;
    data?: RequestData;
};

/** An action that makes a link or button visit with the router: <a href="/posts" use:link>. */
export function link(node: HTMLElement, options: LinkOptions = {}) {
    let opts = options;
    const onClick = (event: MouseEvent) => {
        const href = opts.href ?? node.getAttribute('href');
        if (!href || !shouldIntercept(event)) return;
        event.preventDefault();
        const method = opts.method ?? 'get';
        void router.visit(href, { ...opts, method, preserveState: opts.preserveState ?? method !== 'get' });
    };
    node.addEventListener('click', onClick);
    return {
        update(next: LinkOptions = {}) {
            opts = next;
        },
        destroy() {
            node.removeEventListener('click', onClick);
        },
    };
}
