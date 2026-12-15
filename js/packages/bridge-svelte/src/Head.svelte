<!-- Sets the document title, through the title callback of createBridgeApp. -->
<script lang="ts">
    import { formatTitle } from './title.js';

    let { title }: { title?: string } = $props();
</script>

<svelte:head>
    {#if title !== undefined}
        <title>{formatTitle(title)}</title>
    {/if}
</svelte:head>
