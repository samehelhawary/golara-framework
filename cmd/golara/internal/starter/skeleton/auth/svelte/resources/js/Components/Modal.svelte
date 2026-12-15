<script>
    let { show = false, maxWidth = '2xl', closeable = true, onclose = () => {}, children } = $props();

    const widths = { sm: 'sm:max-w-sm', md: 'sm:max-w-md', lg: 'sm:max-w-lg', xl: 'sm:max-w-xl', '2xl': 'sm:max-w-2xl' };

    const close = () => {
        if (closeable) onclose();
    };

    $effect(() => {
        document.body.style.overflow = show ? 'hidden' : '';
        return () => (document.body.style.overflow = '');
    });
</script>

<svelte:window onkeydown={(e) => show && e.key === 'Escape' && close()} />

{#if show}
    <div class="fixed inset-0 overflow-y-auto px-4 py-6 sm:px-0 z-50 flex items-center" role="dialog" aria-modal="true">
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="fixed inset-0 bg-gray-500/75 dark:bg-gray-900/75" onclick={close}></div>
        <div class="relative mb-6 bg-white dark:bg-gray-800 rounded-lg overflow-hidden shadow-xl sm:w-full sm:mx-auto {widths[maxWidth]}">
            {@render children?.()}
        </div>
    </div>
{/if}
