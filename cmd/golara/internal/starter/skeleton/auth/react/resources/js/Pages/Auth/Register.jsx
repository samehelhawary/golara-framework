import { Head, Link, useForm } from '@golara/bridge-react';
import InputError from '@/Components/InputError';
import InputLabel from '@/Components/InputLabel';
import PrimaryButton from '@/Components/PrimaryButton';
import TextInput from '@/Components/TextInput';
import GuestLayout from '@/Layouts/GuestLayout';

export default function Register() {
    const form = useForm({ name: '', email: '', password: '', password_confirmation: '' });

    const submit = (e) => {
        e.preventDefault();
        form.post('/register', { onFinish: () => form.reset('password', 'password_confirmation') });
    };

    const field = (name, label, type, autoComplete, extra = {}) => (
        <div className={name === 'name' ? '' : 'mt-4'}>
            <InputLabel htmlFor={name} value={label} />
            <TextInput
                id={name}
                type={type}
                name={name}
                value={form.data[name]}
                className="mt-1 block w-full"
                autoComplete={autoComplete}
                onChange={(e) => form.setData(name, e.target.value)}
                required
                {...extra}
            />
            <InputError message={form.errors[name]} className="mt-2" />
        </div>
    );

    return (
        <GuestLayout>
            <Head title="Register" />

            <form onSubmit={submit}>
                {field('name', 'Name', 'text', 'name', { isFocused: true })}
                {field('email', 'Email', 'email', 'username')}
                {field('password', 'Password', 'password', 'new-password')}
                {field('password_confirmation', 'Confirm Password', 'password', 'new-password')}

                <div className="mt-4 flex items-center justify-end">
                    <Link
                        href="/login"
                        className="rounded-md text-sm text-gray-600 dark:text-gray-400 underline hover:text-gray-900 dark:hover:text-gray-100 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 dark:focus:ring-offset-gray-800"
                    >
                        Already registered?
                    </Link>
                    <PrimaryButton className="ms-4" disabled={form.processing}>
                        Register
                    </PrimaryButton>
                </div>
            </form>
        </GuestLayout>
    );
}
