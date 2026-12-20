# Starter kits

A starter kit gives a new or existing application registration, login, password reset, email verification, password confirmation and a profile page. It writes them as application code in your module: controllers, routes, views and feature tests you own and change. The server side of the stacks with pages is the same, described in [Authentication](authentication.md#starter); the stack decides how the pages look and are built. The `api` stack has no pages: it answers with JSON and API tokens.

| Stack | Gives | Needs Node |
|---|---|---|
| `katana` (default) | Katana views and components styled with Tailwind CSS, with Alpine.js for the dropdown, the mobile menu and the delete-account dialog; built with Vite | yes |
| `react`, `vue`, `svelte` | A single-page application on [Golara Bridge](../basics/bridge.md): the pages are React, Vue or Svelte components styled with Tailwind CSS, and the controllers render them with `bridge.Render` | yes |
| `api` | An API-only application: JSON endpoints that issue [API tokens](api-tokens.md), for a single-page application or a mobile app | no |
| `plain` | Katana views with a small plain stylesheet; nothing to build | no |

## Installing

In a new application:

```sh
golara new blog --auth            # asks which stack, then whether to keep dark mode
golara new blog --auth=katana --dark
golara new blog --auth=react      # or vue, svelte
golara new blog --auth=plain
golara new shop --auth=api        # an API-only application; also: --api --auth
```

In an existing web application:

```sh
golara auth:install               # asks which stack, then whether to keep dark mode
golara auth:install katana --dark
golara auth:install vue --dark
golara auth:install plain
```

A stack named on the command line skips the question, and `--dark` skips the second one. The questions are asked only on a terminal. Without one, `golara new --auth` uses `katana`, and `golara auth:install` stops and asks you to name a stack, so scripts and `golara dock golara auth:install …` always say what they install.

An API-only application takes only the `api` stack, and the stacks with pages need an application with views, so `golara auth:install` in an API-only application installs `api` without asking, and refuses the others.

`auth:install` writes the same files as `golara new --auth` with that stack, and it follows the rules in [Adding it to an existing application](authentication.md#adding-it-to-an-existing-application): files that already match are left alone, the starter's own `routes/web.go` is replaced (and, for `react`, `vue` and `svelte`, its `tests/feature/example_test.go`, as the welcome page becomes a component), and any other file with different contents stops the command before it writes anything, unless you pass `--force`. It refuses an API-only application, which has no views.

| Flag | Does |
|---|---|
| `--dark` | Keeps the `dark:` classes of the views or components, so the pages follow the system's dark mode. Without it they are removed when the files are written |
| `--social` | Adds sign-in with GitHub, Google, Microsoft or OpenID Connect: buttons under the login and register forms, the routes, a controller and the `social_accounts` table. Not with the `api` stack. See [Social login](social-login.md) |
| `--no-build` | Skips `npm install` and `npm run build` |
| `--force` | (`auth:install`) Overwrites files that exist with other contents |

## The katana stack

The stack adds these files to the application:

| File | Holds |
|---|---|
| `package.json` | Vite, Tailwind CSS with its Vite plugin and the forms plugin, and Alpine.js |
| `vite.config.js`, `vite.golara.js` | The Vite configuration and the application's Vite plugin |
| `resources/css/app.css`, `resources/js/app.js` | The two entry points |
| `resources/views/components/*` | `application-logo`, `auth-session-status`, `input-label`, `text-input`, `input-error`, `primary-button`, `secondary-button`, `danger-button`, `nav-link`, `responsive-nav-link`, `dropdown`, `dropdown-link`, `modal` |
| `resources/views/layouts/*` | `app` with `navigation`, and `guest` |
| `resources/views/auth.go` | Helpers for the views: the signed-in user's name and email address, and `hasError` |

The pages use the [components](../basics/views.md#components) like any Katana view: `<x-text-input>`, `<x-input-error field="email">`, `<x-primary-button>`. Change them, or add your own next to them.

After writing the files, the command runs `npm install` and `npm run build` when `npm` is on your `PATH`; otherwise it prints the two commands. `/node_modules`, `/public/build` and `/public/hot` are added to `.gitignore`.

### Building the assets

```sh
npm run dev      # Vite's dev server, with hot reloading
npm run build    # the files for production, in public/build
```

The [`@vite`](../basics/assets.md) directive in the layouts links the entry points. While `npm run dev` runs, the Vite plugin writes the dev server's address to `public/hot` and the pages load the entry points from it, so changing a view or a stylesheet updates the browser at once. Otherwise the pages link the files `npm run build` wrote, through `public/build/manifest.json`.

The dev server listens on `VITE_PORT` (5173 by default) and on the interface `VITE_HOST` names. `golara dock` sets `VITE_HOST`, and the plugin then looks for changed files every 300 ms, because Docker does not report changes in a folder shared from Windows; set `server.watch` in `vite.config.js` to change that. `routes/web.go` serves `public/build` at `/build/…`, without the session middleware; in production a web server or CDN in front of the application can serve the directory instead.

The feature tests do not need built assets: their helpers call `vite.Fake`, so the pages render without a manifest.

### With golara dock

The [`golara dock`](../getting-started/dock.md) image has Node.js, and the `app` container publishes `VITE_PORT`:

```sh
golara dock npm install
golara dock npm run dev
```

## The react, vue and svelte stacks

These stacks make the application a single-page application on [Golara Bridge](../basics/bridge.md). The routes, controllers, middleware, validation and sessions stay on the server, as in the `katana` stack, and the controllers render components instead of views:

<!-- go:prelude
type AuthenticatedSessionController struct{}
-->

```go
func (AuthenticatedSessionController) Create(c *http.Ctx) error {
	return bridge.Render(c, "Auth/Login", bridge.Props{"canResetPassword": true})
}
```

The browser loads the application once; from then on links and forms make Bridge visits, and the server answers with the next page as JSON. Validation errors, redirects and flashed messages work as they do with views.

The stack adds these files:

| File | Holds |
|---|---|
| `package.json` | Vite with the framework's plugin, Tailwind CSS, and the Bridge client: `@golara/bridge-react`, `@golara/bridge-vue` or `@golara/bridge-svelte` |
| `vite.config.js`, `vite.golara.js` | The Vite configuration, with the `@` alias for `resources/js`, and the application's Vite plugin |
| `resources/views/app.katana.html` | The root view: it loads the entry points and prints the page in `data-page` |
| `resources/js/app.jsx` (React), `resources/js/app.js` (Vue, Svelte) | Starts the application with `createBridgeApp` |
| `resources/js/Pages/*` | `Welcome`, `Dashboard`, `Auth/*` and `Profile/Edit` with its three forms in `Profile/Partials` |
| `resources/js/Layouts/*` | `AuthenticatedLayout`, with the navigation, and `GuestLayout` |
| `resources/js/Components/*` | `ApplicationLogo`, `Checkbox`, `InputLabel`, `TextInput`, `InputError`, `PrimaryButton`, `SecondaryButton`, `DangerButton`, `NavLink`, `ResponsiveNavLink`, `Dropdown`, `Modal` |
| `app/http/middleware/handle_bridge_requests.go` | `HandleBridgeRequests`: the Bridge middleware, and the props every page gets |

`routes/web.go` wraps the routes in `HandleBridgeRequests`, which shares two props with every page: `auth.user`, the signed-in user or `null`, and `status`, the message a redirect flashed, such as `profile-updated`. Add the props your layouts need there. A page reads them as props, or through `usePage()`.

The forms use the client's `useForm`: it holds the fields, the errors of the last submission, and whether it is processing. The password and delete-account forms name their [error bags](../basics/bridge.md#validation-errors), `updatePassword` and `userDeletion`, so their errors stay on their own form.

The feature tests check the components and their props with [`AssertBridge`](../testing/http.md#bridge-pages), such as `app.Get("/login").AssertOk().AssertBridge("Auth/Login")`.

Building works as for the `katana` stack: `npm run dev` with hot reloading, or `npm run build`. A new page is a component in `resources/js/Pages` and a route whose handler calls `bridge.Render` with its name.

## The api stack

`golara new shop --auth=api` makes an API-only application (as `--api` does) with these endpoints, under `/api`:

| Endpoint | Does |
|---|---|
| `POST /register` | Creates the user from `name`, `email`, `password` and `password_confirmation`, sends the verification mail, and answers 201 with `{"token": …, "user": …}` |
| `POST /login` | Answers with a new token and the user for `email` and `password`; five failures a minute per address and IP, then 422 |
| `POST /logout` | Revokes the token of the request; 204 |
| `GET /user` | The user the token belongs to |
| `POST /forgot-password` | Mails a password reset link for `email` |
| `POST /reset-password` | Sets the password from `token`, `email`, `password` and `password_confirmation` |
| `GET /verify-email/{id}/{hash}` | The signed link of the verification mail: verifies the address and redirects to `FRONTEND_URL/dashboard?verified=1` |
| `POST /email/verification-notification` | Sends the verification mail again; 202 |

`/register` and `/login` take an optional `device_name`, the token's name (`api` by default). The client sends the token as `Authorization: Bearer <token>`; the routes that need one use the `auth:tokens` middleware. Errors are JSON: 422 with `errors` for invalid input, 401 without a valid token.

The links in the mails lead to your frontend, whose address is `FRONTEND_URL` in `.env` (`http://localhost:3000` by default). The password reset mail links to `FRONTEND_URL/password-reset/{token}?email=…`: that page asks for the new password and posts it to `/api/reset-password`. `AppServiceProvider` sets this link; change it there. The verification link points at the API itself, because it is signed; it works without a token, since it is opened in a browser.

The stack adds the `contrib/apitokens` module to `go.mod` at the framework's version, its provider to `bootstrap/providers.go`, and the `personal_access_tokens` migration. Run `go run ./cmd/app migrate` to create the table. The tests in `tests/feature/auth` call the endpoints with real tokens.

## The plain stack

The `plain` stack writes the views with one small stylesheet in `layouts/styles` and no JavaScript. Nothing is built, so it needs no Node. The tutorials use it, because they change those views step by step.
