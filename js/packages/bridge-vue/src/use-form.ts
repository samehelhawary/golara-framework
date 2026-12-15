import { reactive } from 'vue';
import { Form, type FormFields } from '@golara/bridge';

/**
 * The state of a form, reactive: v-model="form.data.title", form.errors.title,
 * form.processing, form.post(url) and the rest of Form.
 */
export function useForm<T extends FormFields>(initial: T | (() => T)): Form<T> {
    return reactive(new Form<T>(initial)) as unknown as Form<T>;
}
