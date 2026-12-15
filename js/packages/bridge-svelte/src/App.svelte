<!-- The root component: renders the current page's component with its props. -->
<script lang="ts">
    import { router, type Page, type ProgressOptions } from '@golara/bridge';
    import { untrack, type Component } from 'svelte';
    import { setPage } from './page.js';
    import { setHeadCollector } from './head.js';

    interface Props {
        initialPage: Page;
        initialComponent: Component<any>;
        resolveComponent: (name: string) => Promise<Component<any>>;
        progress?: ProgressOptions | false;
        /** @internal On the server: receives the title of the page's Head. */
        collectHead?: (title: string) => void;
    }

    const props: Props = $props();
    // The router starts once, with the server's page: later props are not read.
    const start = untrack(() => ({ ...props }));

    let current = $state.raw({ component: start.initialComponent, page: start.initialPage, key: 0 });
    setPage(start.initialPage);
    setHeadCollector(start.collectHead);

    // On the server there is a page to render, and no router.
    if (typeof window !== 'undefined') router.init({
        initialPage: start.initialPage,
        resolveComponent: start.resolveComponent,
        progress: start.progress,
        swapComponent: ({ component, page, preserveState }) => {
            const next = component as Component<any>;
            current = {
                component: next,
                page,
                key: preserveState && next === current.component ? current.key : current.key + 1,
            };
            setPage(page);
        },
    });

    const PageComponent = $derived(current.component);
</script>

{#key current.key}
    <PageComponent {...current.page.props} />
{/key}
