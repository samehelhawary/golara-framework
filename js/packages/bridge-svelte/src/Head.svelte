<!-- Sets the document title, through the title callback of createBridgeApp; on the server, the head's title. -->
<script lang="ts">
    import { untrack } from 'svelte';
    import { formatTitle } from './title.js';
    import { headCollector } from './head.js';

    let { title }: { title?: string } = $props();

    // The server renders the page once: its title as it starts.
    const collect = headCollector();
    if (collect) untrack(() => title !== undefined && collect(formatTitle(title)));

    // document.title, not <svelte:head>: the root view has a <title>
    // already, and the browser shows the first one.
    $effect(() => {
        if (title !== undefined) document.title = formatTitle(title);
    });
</script>
