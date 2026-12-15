<script>
    import { Head, useForm } from '@golara/bridge-svelte';
    import InputError from '@/Components/InputError.svelte';
    import InputLabel from '@/Components/InputLabel.svelte';
    import PrimaryButton from '@/Components/PrimaryButton.svelte';
    import TextInput from '@/Components/TextInput.svelte';
    import GuestLayout from '@/Layouts/GuestLayout.svelte';

    const form = useForm({ password: '' });

    function submit(e) {
        e.preventDefault();
        $form.post('/confirm-password', { onFinish: () => $form.reset() });
    }
</script>

<Head title="Confirm Password" />

<GuestLayout>
    <div class="mb-4 text-sm text-gray-600 dark:text-gray-400">
        This is a secure area of the application. Please confirm your password before continuing.
    </div>

    <form onsubmit={submit}>
        <div>
            <InputLabel for="password" value="Password" />
            <TextInput id="password" type="password" class="mt-1 block w-full" bind:value={$form.data.password} required isFocused autocomplete="current-password" />
            <InputError class="mt-2" message={$form.errors.password} />
        </div>

        <div class="mt-4 flex justify-end">
            <PrimaryButton class="ms-4" disabled={$form.processing}>Confirm</PrimaryButton>
        </div>
    </form>
</GuestLayout>
