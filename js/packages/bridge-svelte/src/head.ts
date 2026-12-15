import { getContext, setContext } from 'svelte';

const headKey = Symbol('bridge head');

/** @internal Gives Head where to report its title while the server renders the page. */
export function setHeadCollector(collect: ((title: string) => void) | undefined): void {
    if (collect) setContext(headKey, collect);
}

/** @internal Where Head reports its title on the server; undefined in the browser. */
export function headCollector(): ((title: string) => void) | undefined {
    return getContext<((title: string) => void) | undefined>(headKey);
}
