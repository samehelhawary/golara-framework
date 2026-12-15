import { useEffect } from 'react';
import { useHeadCollector, useTitleCallback } from './app.js';

/** Sets the document title, through the App's title callback; on the server, the head's title. */
export function Head({ title }: { title?: string }): null {
    const format = useTitleCallback();
    const collect = useHeadCollector();
    if (collect && title !== undefined) collect(format(title));
    useEffect(() => {
        if (title !== undefined) document.title = format(title);
    }, [title, format]);
    return null;
}
