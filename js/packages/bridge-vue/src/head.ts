import { defineComponent, inject, watchEffect } from 'vue';
import { headKey } from './app.js';
import { formatTitle } from './title.js';

/** Sets the document title, through the App's title callback; on the server, the head's title. */
export const Head = defineComponent({
    name: 'Head',
    props: { title: { type: String, default: undefined } },
    setup(props) {
        const collect = inject(headKey, null);
        if (collect) {
            if (props.title !== undefined) collect(formatTitle(props.title));
            return () => null;
        }
        watchEffect(() => {
            if (props.title !== undefined) document.title = formatTitle(props.title);
        });
        return () => null;
    },
});
