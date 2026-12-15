import { Form, type FormFields } from '@golara/bridge';

/** A store of a Form: $form.data.title, $form.errors, $form.processing, $form.post(url). */
export interface FormStore<T extends FormFields> {
    subscribe(run: (form: Form<T>) => void): () => void;
    /** Notifies the subscribers; Svelte calls it after bind:value={$form.data.title} changes a field. */
    set(form: Form<T>): void;
}

/** The state of a form, as a store. */
export function useForm<T extends FormFields>(initial: T | (() => T)): FormStore<T> {
    const form = new Form<T>(initial);
    const runs = new Set<(form: Form<T>) => void>();
    const notify = () => runs.forEach((run) => run(form));
    form.subscribe(notify);
    return {
        subscribe(run) {
            runs.add(run);
            run(form);
            return () => runs.delete(run);
        },
        set: notify,
    };
}
