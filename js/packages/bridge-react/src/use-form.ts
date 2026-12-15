import { useEffect, useState } from 'react';
import { Form, type FormFields } from '@golara/bridge';

/**
 * The state of a form: form.data, form.setData, form.errors, form.processing,
 * form.post(url) and the rest of Form. The component re-renders on every change.
 */
export function useForm<T extends FormFields>(initial: T | (() => T)): Form<T> {
    const [form] = useState(() => new Form<T>(initial));
    const [, setVersion] = useState(0);
    useEffect(() => {
        const off = form.subscribe(() => setVersion((v) => v + 1));
        return () => {
            off();
        };
    }, [form]);
    return form;
}
