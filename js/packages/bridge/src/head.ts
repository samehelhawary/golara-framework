/** What a server-side render returns: the elements for the document's head, and the HTML for the element the client mounts on. */
export interface RenderResult {
    head: string[];
    body: string;
}

/** Escapes text for HTML, as a title's. */
export function escapeHtml(s: string): string {
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

/** The head elements of a page: its title, when it has one. */
export function titleHead(title: string | undefined): string[] {
    return title === undefined ? [] : [`<title>${escapeHtml(title)}</title>`];
}
