import { createElement, type AnchorHTMLAttributes, type MouseEvent, type ReactNode, type Ref } from 'react';
import { router, shouldIntercept, type Method, type RequestData, type VisitOptions } from '@golara/bridge';

export type LinkProps = Omit<AnchorHTMLAttributes<HTMLElement>, 'onClick'> &
    Omit<VisitOptions, 'data' | 'method'> & {
        href: string;
        method?: Method;
        data?: RequestData;
        /** The element: "a" by default, a button for a method other than get. */
        as?: 'a' | 'button';
        onClick?: (event: MouseEvent<HTMLElement>) => void;
        ref?: Ref<HTMLElement>;
        children?: ReactNode;
    };

/** A link that visits its href with the router instead of loading a page. */
export function Link({
    href,
    method = 'get',
    data,
    replace,
    preserveState,
    preserveScroll,
    only,
    except,
    headers,
    errorBag,
    onBefore,
    onStart,
    onSuccess,
    onError,
    onCancel,
    onFinish,
    as,
    onClick,
    children,
    ...rest
}: LinkProps) {
    const tag = as ?? (method === 'get' ? 'a' : 'button');
    const visit = (event: MouseEvent<HTMLElement>) => {
        onClick?.(event);
        if (!shouldIntercept(event.nativeEvent)) return;
        event.preventDefault();
        void router.visit(href, {
            method,
            data,
            replace,
            preserveState: preserveState ?? method !== 'get',
            preserveScroll,
            only,
            except,
            headers,
            errorBag,
            onBefore,
            onStart,
            onSuccess,
            onError,
            onCancel,
            onFinish,
        });
    };
    return createElement(
        tag,
        { ...rest, ...(tag === 'a' ? { href } : { type: 'button' }), onClick: visit },
        children,
    );
}
