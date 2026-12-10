package vite

// The prefetch scripts of the source framework, verbatim; the
// placeholders {{nonce}}, {{event}}, {{assets}} and {{concurrency}} are
// replaced when rendering.

const waterfallScript = `
<script{{nonce}}>
     window.addEventListener('{{event}}', () => window.setTimeout(() => {
        const makeLink = (asset) => {
            const link = document.createElement('link')

            Object.keys(asset).forEach((attribute) => {
                link.setAttribute(attribute, asset[attribute])
            })

            return link
        }

        const loadNext = (assets, count) => window.setTimeout(() => {
            if (count > assets.length) {
                count = assets.length

                if (count === 0) {
                    return
                }
            }

            const fragment = new DocumentFragment

            while (count > 0) {
                const link = makeLink(assets.shift())
                fragment.append(link)
                count--

                if (assets.length) {
                    link.onload = () => loadNext(assets, 1)
                    link.onerror = () => loadNext(assets, 1)
                }
            }

            document.head.append(fragment)
        })

        loadNext({{assets}}, {{concurrency}})
    }))
</script>`

const aggressiveScript = `
<script{{nonce}}>
     window.addEventListener('{{event}}', () => window.setTimeout(() => {
        const makeLink = (asset) => {
            const link = document.createElement('link')

            Object.keys(asset).forEach((attribute) => {
                link.setAttribute(attribute, asset[attribute])
            })

            return link
        }

        const fragment = new DocumentFragment;
        {{assets}}.forEach((asset) => fragment.append(makeLink(asset)))
        document.head.append(fragment)
     }))
</script>`

const reactRefreshScript = `<script type="module" {{attrs}}>
    import RefreshRuntime from '{{url}}'
    RefreshRuntime.injectIntoGlobalHook(window)
    window.$RefreshReg$ = () => {}
    window.$RefreshSig$ = () => (type) => type
    window.__vite_plugin_react_preamble_installed__ = true
</script>`
