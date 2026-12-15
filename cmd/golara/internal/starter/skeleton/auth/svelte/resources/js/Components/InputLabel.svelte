<script>
    let { value = undefined, class: className = '', children, ...rest } = $props();
</script>

<label {...rest} class="block font-medium text-sm text-gray-700 dark:text-gray-300 {className}">
    {#if value}{value}{:else}{@render children?.()}{/if}
</label>
