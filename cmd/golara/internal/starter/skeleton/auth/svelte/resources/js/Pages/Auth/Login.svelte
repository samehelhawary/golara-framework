<script>
    import { Head, Link, useForm } from '@golara/bridge-svelte';
    import Checkbox from '@/Components/Checkbox.svelte';
    import InputError from '@/Components/InputError.svelte';
    import InputLabel from '@/Components/InputLabel.svelte';
    import PrimaryButton from '@/Components/PrimaryButton.svelte';
    import TextInput from '@/Components/TextInput.svelte';
    import GuestLayout from '@/Layouts/GuestLayout.svelte';

    let { status, canResetPassword } = $props();

    const form = useForm({ email: '', password: '', remember: false });

    function submit(e) {
        e.preventDefault();
        $form.post('/login', { onFinish: () => $form.reset('password') });
    }
</script>

<Head title="Log in" />

<GuestLayout>
    {#if status}
        <div class="mb-4 font-medium text-sm text-green-600 dark:text-green-400">{status}</div>
    {/if}

    <form onsubmit={submit}>
        <div>
            <InputLabel for="email" value="Email" />
            <TextInput id="email" type="email" class="mt-1 block w-full" bind:value={$form.data.email} required isFocused autocomplete="username" />
            <InputError class="mt-2" message={$form.errors.email} />
        </div>

        <div class="mt-4">
            <InputLabel for="password" value="Password" />
            <TextInput id="password" type="password" class="mt-1 block w-full" bind:value={$form.data.password} required autocomplete="current-password" />
            <InputError class="mt-2" message={$form.errors.password} />
        </div>

        <div class="mt-4 block">
            <label class="flex items-center">
                <Checkbox name="remember" bind:checked={$form.data.remember} />
                <span class="ms-2 text-sm text-gray-600 dark:text-gray-400">Remember me</span>
            </label>
        </div>

        <div class="mt-4 flex items-center justify-end">
            {#if canResetPassword}
                <Link href="/forgot-password" class="rounded-md text-sm text-gray-600 dark:text-gray-400 underline hover:text-gray-900 dark:hover:text-gray-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 dark:focus:ring-offset-gray-800">Forgot your password?</Link>
            {/if}
            <PrimaryButton class="ms-4" disabled={$form.processing}>Log in</PrimaryButton>
        </div>
    </form>
</GuestLayout>
