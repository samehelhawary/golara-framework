<!-- Sets the document title, through the title callback of createBridgeApp. -->
<script lang="ts">
    import { formatTitle } from './title.js';

    let { title }: { title?: string } = $props();

    // document.title, not <svelte:head>: the root view has a <title>
    // already, and the browser shows the first one.
    $effect(() => {
        if (title !== undefined) document.title = formatTitle(title);
    });
</script>
