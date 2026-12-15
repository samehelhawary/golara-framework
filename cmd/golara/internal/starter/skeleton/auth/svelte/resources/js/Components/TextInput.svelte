<script>
    let { value = $bindable(''), isFocused = false, class: className = '', ...rest } = $props();
    let input;

    $effect(() => {
        if (isFocused) input.focus();
    });

    /** Focuses the input: bind:this={component} then component.focus(). */
    export function focus() {
        input.focus();
    }
</script>

<input
    {...rest}
    bind:this={input}
    bind:value
    class="border-gray-300 dark:border-gray-700 dark:bg-gray-900 dark:text-gray-300 focus:border-indigo-500 dark:focus:border-indigo-600 focus:ring-indigo-500 dark:focus:ring-indigo-600 rounded-md shadow-sm {className}"
/>
