import { defineComponent, watchEffect } from 'vue';
import { formatTitle } from './title.js';

/** Sets the document title, through the App's title callback. */
export const Head = defineComponent({
    name: 'Head',
    props: { title: { type: String, default: undefined } },
    setup(props) {
        watchEffect(() => {
            if (props.title !== undefined) document.title = formatTitle(props.title);
        });
        return () => null;
    },
});
