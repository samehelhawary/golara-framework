import { defineComponent, h, type PropType } from 'vue';
import { router, shouldIntercept, type Method, type RequestData } from '@golara/bridge';

/** A link that visits its href with the router instead of loading a page. */
export const Link = defineComponent({
    name: 'Link',
    props: {
        href: { type: String, required: true },
        method: { type: String as PropType<Method>, default: 'get' },
        data: { type: Object as PropType<RequestData>, default: () => ({}) },
        /** The element: "a" by default, a button for a method other than get. */
        as: { type: String as PropType<'a' | 'button'>, default: undefined },
        replace: { type: Boolean, default: false },
        preserveState: { type: Boolean, default: undefined },
        preserveScroll: { type: Boolean, default: false },
        only: { type: Array as PropType<string[]>, default: undefined },
        except: { type: Array as PropType<string[]>, default: undefined },
        headers: { type: Object as PropType<Record<string, string>>, default: undefined },
    },
    setup(props, { slots }) {
        return () => {
            const tag = props.as ?? (props.method === 'get' ? 'a' : 'button');
            return h(
                tag,
                {
                    ...(tag === 'a' ? { href: props.href } : { type: 'button' }),
                    onClick: (event: MouseEvent) => {
                        if (!shouldIntercept(event)) return;
                        event.preventDefault();
                        void router.visit(props.href, {
                            method: props.method,
                            data: props.data,
                            replace: props.replace,
                            preserveState: props.preserveState ?? props.method !== 'get',
                            preserveScroll: props.preserveScroll,
                            only: props.only,
                            except: props.except,
                            headers: props.headers,
                        });
                    },
                },
                slots.default?.(),
            );
        };
    },
});
