<script>
    import { tick } from 'svelte';
    import { useForm } from '@golara/bridge-svelte';
    import DangerButton from '@/Components/DangerButton.svelte';
    import InputError from '@/Components/InputError.svelte';
    import InputLabel from '@/Components/InputLabel.svelte';
    import Modal from '@/Components/Modal.svelte';
    import SecondaryButton from '@/Components/SecondaryButton.svelte';
    import TextInput from '@/Components/TextInput.svelte';

    let { class: className = '' } = $props();
    let confirming = $state(false);
    let passwordInput = $state();

    const form = useForm({ password: '' });

    async function confirmUserDeletion() {
        confirming = true;
        await tick();
        passwordInput?.focus();
    }

    function closeModal() {
        confirming = false;
        $form.clearErrors();
        $form.reset();
    }

    function deleteUser(e) {
        e.preventDefault();
        $form.delete('/profile', {
            errorBag: 'userDeletion',
            preserveScroll: true,
            onSuccess: () => closeModal(),
            onError: () => passwordInput?.focus(),
            onFinish: () => $form.reset(),
        });
    }
</script>

<section class="space-y-6 {className}">
    <header>
        <h2 class="text-lg font-medium text-gray-900 dark:text-gray-100">Delete Account</h2>
        <p class="mt-1 text-sm text-gray-600 dark:text-gray-400">
            Once your account is deleted, all of its resources and data will be permanently deleted. Before deleting your account, please download any data or information that you wish to retain.
        </p>
    </header>

    <DangerButton onclick={confirmUserDeletion}>Delete Account</DangerButton>

    <Modal show={confirming} onclose={closeModal}>
        <form onsubmit={deleteUser} class="p-6">
            <h2 class="text-lg font-medium text-gray-900 dark:text-gray-100">Are you sure you want to delete your account?</h2>
            <p class="mt-1 text-sm text-gray-600 dark:text-gray-400">
                Once your account is deleted, all of its resources and data will be permanently deleted. Please enter your password to confirm you would like to permanently delete your account.
            </p>

            <div class="mt-6">
                <InputLabel for="password" value="Password" class="sr-only" />
                <TextInput id="password" bind:this={passwordInput} bind:value={$form.data.password} type="password" class="mt-1 block w-3/4" placeholder="Password" />
                <InputError message={$form.errors.password} class="mt-2" />
            </div>

            <div class="mt-6 flex justify-end">
                <SecondaryButton onclick={closeModal}>Cancel</SecondaryButton>
                <DangerButton class="ms-3" disabled={$form.processing}>Delete Account</DangerButton>
            </div>
        </form>
    </Modal>
</section>
