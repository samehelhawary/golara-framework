<script lang="ts">
    import { Head, Link, page } from '../src/index';

    let { posts }: { posts: string[] } = $props();
</script>

<Head title="Posts" />
<main>
    <nav data-testid="nav">{$page.props.app}</nav>
    <h1>Posts</h1>
    <ul>
        {#each posts as p (p)}<li>{p}</li>{/each}
    </ul>
    <Link href="/posts/create" class="new">New post</Link>
    <Link href="/logout" method="post">Log out</Link>
</main>
