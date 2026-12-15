import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Form, router, type Page } from '../src/index';

function json(p: Partial<Page['props']> = {}, url = '/posts'): Response {
    const page: Page = { component: 'Posts/Create', url, version: '', props: { errors: {}, ...p } };
    return new Response(JSON.stringify(page), { headers: { 'X-Bridge': 'true' } });
}

let fetchMock: ReturnType<typeof vi.fn>;

beforeEach(async () => {
    window.history.replaceState(null, '', '/posts/create');
    fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    window.scrollTo = vi.fn() as unknown as typeof window.scrollTo;
    await router.init({
        initialPage: { component: 'Posts/Create', url: '/posts/create', version: '', props: { errors: {} } },
        resolveComponent: (n) => n,
        swapComponent: () => {},
        progress: false,
    });
});

afterEach(() => vi.unstubAllGlobals());

it('tracks data, dirtiness and resets', () => {
    const form = new Form({ title: '', tags: ['a'] });
    const changes = vi.fn();
    form.subscribe(changes);

    form.setData('title', 'Hello');
    expect(form.isDirty).toBe(true);
    form.setData((d) => ({ ...d, tags: [...d.tags, 'b'] }));
    expect(form.data).toEqual({ title: 'Hello', tags: ['a', 'b'] });
    form.reset('tags');
    expect(form.data).toEqual({ title: 'Hello', tags: ['a'] });
    form.setDefaults();
    expect(form.isDirty).toBe(false);
    form.setData({ title: 'x' }).reset();
    expect(form.data.title).toBe('Hello');
    expect(changes).toHaveBeenCalled();
});

it('submits, and keeps the errors of a failed submission', async () => {
    const form = new Form({ title: '' });
    fetchMock.mockResolvedValue(json({ errors: { title: 'The title is required.' } }, '/posts/create'));
    const states: boolean[] = [];
    form.subscribe(() => states.push(form.processing));

    await form.post('/posts');

    expect(JSON.parse((fetchMock.mock.calls[0][1] as RequestInit).body as string)).toEqual({ title: '' });
    expect(form.errors).toEqual({ title: 'The title is required.' });
    expect(form.hasErrors).toBe(true);
    expect(form.processing).toBe(false);
    expect(states).toContain(true);
    expect(form.wasSuccessful).toBe(false);
});

it('clears the errors after a successful submission and transforms the data', async () => {
    vi.useFakeTimers();
    const form = new Form({ title: 'Hi' }).setError('title', 'old');
    form.transform((d) => ({ ...d, slug: 'hi' }));
    fetchMock.mockResolvedValue(json({}, '/posts/1'));
    const onSuccess = vi.fn();

    await form.put('/posts/1', { onSuccess });

    expect(JSON.parse((fetchMock.mock.calls[0][1] as RequestInit).body as string)).toEqual({ title: 'Hi', slug: 'hi' });
    expect(form.errors).toEqual({});
    expect(form.wasSuccessful && form.recentlySuccessful).toBe(true);
    expect(onSuccess).toHaveBeenCalled();
    vi.advanceTimersByTime(2000);
    expect(form.recentlySuccessful).toBe(false);
    vi.useRealTimers();
});
