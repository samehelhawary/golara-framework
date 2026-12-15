# @golara/bridge

The protocol client of [Golara Bridge](https://github.com/samehelhawary/golara-framework/blob/main/site/content/basics/bridge.md): single-page applications on the server-side routes,
controllers and validation of a Golara application, with no API to design.

It holds the `router` (visits, history, partial reloads, file uploads, the asset-version reload),
the `Form` state and the progress bar. Applications use it through a framework package:
[@golara/bridge-react](https://www.npmjs.com/package/@golara/bridge-react),
[@golara/bridge-vue](https://www.npmjs.com/package/@golara/bridge-vue) or
[@golara/bridge-svelte](https://www.npmjs.com/package/@golara/bridge-svelte).

```js
import { router } from '@golara/bridge';

router.post('/posts', { title: 'Hello' });
router.reload({ only: ['notifications'] });
```

`@golara/bridge/server` holds `createServer`, the Node server that renders pages for
[server-side rendering](https://github.com/samehelhawary/golara-framework/blob/main/site/content/basics/bridge.md#server-side-rendering).

The [documentation](https://github.com/samehelhawary/golara-framework/blob/main/site/content/basics/bridge.md) describes the client and the protocol.
