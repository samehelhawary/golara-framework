<script>
    import { Head, Link, useForm } from '@golara/bridge-svelte';
    import PrimaryButton from '@/Components/PrimaryButton.svelte';
    import GuestLayout from '@/Layouts/GuestLayout.svelte';

    let { status } = $props();

    const form = useForm({});

    function submit(e) {
        e.preventDefault();
        $form.post('/email/verification-notification');
    }
</script>

<Head title="Email Verification" />

<GuestLayout>
    <div class="mb-4 text-sm text-gray-600 dark:text-gray-400">
        Thanks for signing up! Before getting started, could you verify your email address by clicking on the link we just emailed to you? If you didn't receive the email, we will gladly send you another.
    </div>

    {#if status === 'verification-link-sent'}
        <div class="mb-4 font-medium text-sm text-green-600 dark:text-green-400">
            A new verification link has been sent to the email address you provided during registration.
        </div>
    {/if}

    <form onsubmit={submit}>
        <div class="mt-4 flex items-center justify-between">
            <PrimaryButton disabled={$form.processing}>Resend Verification Email</PrimaryButton>
            <Link href="/logout" method="post" as="button" class="rounded-md text-sm text-gray-600 dark:text-gray-400 underline hover:text-gray-900 dark:hover:text-gray-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 dark:focus:ring-offset-gray-800">Log Out</Link>
        </div>
    </form>
</GuestLayout>
