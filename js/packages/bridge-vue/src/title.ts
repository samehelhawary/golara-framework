/** Builds the document title from a page's title, as Head sets it. */
export type TitleCallback = (title: string) => string;

let callback: TitleCallback = (t) => t;

/** @internal Sets the App's title callback. */
export function setTitleCallback(fn: TitleCallback): void {
    callback = fn;
}

/** @internal Formats a Head title. */
export function formatTitle(title: string): string {
    return callback(title);
}
