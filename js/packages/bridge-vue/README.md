# @golara/bridge-vue

[Golara Bridge](https://github.com/samehelhawary/golara-framework/blob/main/site/content/basics/bridge.md) for Vue 3: `createBridgeApp`, `Link`, `useForm`, `usePage` and `Head`.
Pages are Vue 3 components that the server's controllers render with their props, as views:

```go
return bridge.Render(c, "Posts/Show", bridge.Props{"post": post})
```

```sh
npm install @golara/bridge-vue
```

The [documentation](https://github.com/samehelhawary/golara-framework/blob/main/site/content/basics/bridge.md#the-client) shows how to start the application, and how to write
links, forms and layouts.

`@golara/bridge-vue/server` exports `createServer`, for the bundle that renders pages on the server; see
[server-side rendering](https://github.com/samehelhawary/golara-framework/blob/main/site/content/basics/bridge.md#server-side-rendering).
