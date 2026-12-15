# Golara Bridge clients

The npm packages of [Golara Bridge](../site/content/basics/bridge.md), which builds single-page
applications with React, Vue or Svelte on Golara's server-side routes and controllers:

| Package | Holds |
|---|---|
| `@golara/bridge` | The protocol: the router, visits, history, partial reloads, the progress bar |
| `@golara/bridge-react` | `createBridgeApp`, `Link`, `useForm`, `usePage` and `Head` for React |
| `@golara/bridge-vue` | The same for Vue 3 |
| `@golara/bridge-svelte` | The same for Svelte 5 |

```sh
npm install          # in js/
npm run build
npm run typecheck
npm test
```

The packages build with `tsc` into each package's `dist/`. Their versions follow semver on
their own, starting at 0.1.0.
