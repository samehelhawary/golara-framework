import { useEffect } from 'react';
import { useTitleCallback } from './app.js';

/** Sets the document title, through the App's title callback. */
export function Head({ title }: { title?: string }): null {
    const format = useTitleCallback();
    useEffect(() => {
        if (title !== undefined) document.title = format(title);
    }, [title, format]);
    return null;
}
