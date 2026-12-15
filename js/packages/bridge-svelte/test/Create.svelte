<script lang="ts">
    import { useForm } from '../src/index';

    const form = useForm({ title: '' });
</script>

<form onsubmit={(e) => { e.preventDefault(); $form.post('/posts'); }}>
    <input bind:value={$form.data.title} />
    {#if $form.errors.title}<p class="error">{$form.errors.title}</p>{/if}
    <button disabled={$form.processing}>Save</button>
</form>
