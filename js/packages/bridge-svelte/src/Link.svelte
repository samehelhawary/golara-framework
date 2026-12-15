<!-- A link that visits its href with the router instead of loading a page. -->
<script lang="ts">
    import type { Method, RequestData } from '@golara/bridge';
    import type { Snippet } from 'svelte';
    import { link } from './link.js';

    interface Props {
        href: string;
        method?: Method;
        data?: RequestData;
        as?: 'a' | 'button';
        replace?: boolean;
        preserveState?: boolean;
        preserveScroll?: boolean;
        only?: string[];
        except?: string[];
        headers?: Record<string, string>;
        children?: Snippet;
        [attribute: string]: unknown;
    }

    let {
        href,
        method = 'get',
        data,
        as,
        replace,
        preserveState,
        preserveScroll,
        only,
        except,
        headers,
        children,
        ...rest
    }: Props = $props();

    const tag = $derived(as ?? (method === 'get' ? 'a' : 'button'));
</script>

<svelte:element
    this={tag}
    {...rest}
    href={tag === 'a' ? href : undefined}
    type={tag === 'button' ? 'button' : undefined}
    role={tag === 'a' ? undefined : 'button'}
    use:link={{ href, method, data, replace, preserveState, preserveScroll, only, except, headers }}
>
    {@render children?.()}
</svelte:element>
