# Security policy

## Supported versions

Security fixes are released for the latest minor version of Golara (currently 1.6) and of each `contrib/*` module. Upgrading within 1.x is safe: see [API stability](README.md#api-stability).

| Version | Supported |
|---|---|
| 1.6.x | yes |
| < 1.6 | no: upgrade to 1.6 |

The npm packages `@golara/bridge`, `@golara/bridge-react`, `@golara/bridge-vue` and `@golara/bridge-svelte` get fixes in their latest minor version.

## Reporting a vulnerability

Please do not open a public issue, discussion or pull request for a vulnerability.

Report it privately through GitHub: on the repository's **Security** tab, choose **Report a vulnerability** ([direct link](https://github.com/samehelhawary/golara-framework/security/advisories/new)). Include:

- the affected package or module, and the version;
- what an attacker can do, and under which configuration;
- steps or a small program that reproduce it.

What happens next:

- You get an answer within 3 working days.
- The fix is developed in a private fork of the advisory, and you are welcome to review it.
- A patch release is published with a GitHub security advisory and a CVE when one applies, which credits you unless you prefer otherwise.
- Please keep the issue private until the release is out; we aim for 30 days or less.

## Scope

In scope: the framework module, the `contrib/*` modules, the `golara` CLI and the code it generates (application skeletons and starter kits), and the npm packages under `js/`.

Out of scope: vulnerabilities in dependencies that Golara does not make reachable, and applications built with Golara (report those to their owners). If you are unsure, report it anyway.
