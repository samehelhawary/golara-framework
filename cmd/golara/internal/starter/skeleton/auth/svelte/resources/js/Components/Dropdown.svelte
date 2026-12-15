<script>
    let { align = 'right', width = 'w-48', contentClasses = 'py-1 bg-white dark:bg-gray-700', trigger, content } = $props();
    let open = $state(false);
    const alignment = $derived(align === 'left' ? 'origin-top-left start-0' : 'origin-top-right end-0');
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && (open = false)} />

<div class="relative">
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div onclick={() => (open = !open)}>
        {@render trigger()}
    </div>

    {#if open}
        <!-- A click outside the menu closes it. -->
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="fixed inset-0 z-40" onclick={() => (open = false)}></div>

        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="absolute z-50 mt-2 rounded-md shadow-lg {width} {alignment}" onclick={() => (open = false)}>
            <div class="rounded-md ring-1 ring-black/5 {contentClasses}">
                {@render content()}
            </div>
        </div>
    {/if}
</div>
