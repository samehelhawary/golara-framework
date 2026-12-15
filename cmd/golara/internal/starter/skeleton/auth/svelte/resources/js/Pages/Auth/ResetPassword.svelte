<script>
    import { Head, useForm } from '@golara/bridge-svelte';
    import InputError from '@/Components/InputError.svelte';
    import InputLabel from '@/Components/InputLabel.svelte';
    import PrimaryButton from '@/Components/PrimaryButton.svelte';
    import TextInput from '@/Components/TextInput.svelte';
    import GuestLayout from '@/Layouts/GuestLayout.svelte';

    let { token, email } = $props();

    // The form starts from the link's token and address.
    // svelte-ignore state_referenced_locally
    const form = useForm({ token, email, password: '', password_confirmation: '' });

    function submit(e) {
        e.preventDefault();
        $form.post('/reset-password', { onFinish: () => $form.reset('password', 'password_confirmation') });
    }
</script>

<Head title="Reset Password" />

<GuestLayout>
    <form onsubmit={submit}>
        <div>
            <InputLabel for="email" value="Email" />
            <TextInput id="email" type="email" class="mt-1 block w-full" bind:value={$form.data.email} required autocomplete="username" />
            <InputError class="mt-2" message={$form.errors.email} />
        </div>

        <div class="mt-4">
            <InputLabel for="password" value="Password" />
            <TextInput id="password" type="password" class="mt-1 block w-full" bind:value={$form.data.password} required isFocused autocomplete="new-password" />
            <InputError class="mt-2" message={$form.errors.password} />
        </div>

        <div class="mt-4">
            <InputLabel for="password_confirmation" value="Confirm Password" />
            <TextInput
                id="password_confirmation"
                type="password"
                class="mt-1 block w-full"
                bind:value={$form.data.password_confirmation}
                required
                autocomplete="new-password"
            />
            <InputError class="mt-2" message={$form.errors.password_confirmation} />
        </div>

        <div class="mt-4 flex items-center justify-end">
            <PrimaryButton disabled={$form.processing}>Reset Password</PrimaryButton>
        </div>
    </form>
</GuestLayout>
