<script>
    let { message = '', class: className = '' } = $props();
</script>

{#if message}
    <p class="text-sm text-red-600 dark:text-red-400 {className}">{message}</p>
{/if}
