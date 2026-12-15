<script>
    import { Head, Link, useForm } from '@golara/bridge-svelte';
    import InputError from '@/Components/InputError.svelte';
    import InputLabel from '@/Components/InputLabel.svelte';
    import PrimaryButton from '@/Components/PrimaryButton.svelte';
    import TextInput from '@/Components/TextInput.svelte';
    import GuestLayout from '@/Layouts/GuestLayout.svelte';

    const form = useForm({ name: '', email: '', password: '', password_confirmation: '' });

    function submit(e) {
        e.preventDefault();
        $form.post('/register', { onFinish: () => $form.reset('password', 'password_confirmation') });
    }
</script>

<Head title="Register" />

<GuestLayout>
    <form onsubmit={submit}>
        <div>
            <InputLabel for="name" value="Name" />
            <TextInput id="name" type="text" class="mt-1 block w-full" bind:value={$form.data.name} required isFocused autocomplete="name" />
            <InputError class="mt-2" message={$form.errors.name} />
        </div>

        <div class="mt-4">
            <InputLabel for="email" value="Email" />
            <TextInput id="email" type="email" class="mt-1 block w-full" bind:value={$form.data.email} required autocomplete="username" />
            <InputError class="mt-2" message={$form.errors.email} />
        </div>

        <div class="mt-4">
            <InputLabel for="password" value="Password" />
            <TextInput id="password" type="password" class="mt-1 block w-full" bind:value={$form.data.password} required autocomplete="new-password" />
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
            <Link href="/login" class="rounded-md text-sm text-gray-600 dark:text-gray-400 underline hover:text-gray-900 dark:hover:text-gray-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 dark:focus:ring-offset-gray-800">Already registered?</Link>
            <PrimaryButton class="ms-4" disabled={$form.processing}>Register</PrimaryButton>
        </div>
    </form>
</GuestLayout>
