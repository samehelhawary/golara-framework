// The Vite plugin of a Golara application. While the dev server runs, it
// writes the server's address to public/hot, so the @vite directive loads
// the entry points from it with hot reloading. A build writes the files
// and the manifest.json that the vite package reads to public/build.
//
// With ssr, the entry point of the server-side rendering bundle, "vite
// build --ssr" writes the bundle to bootstrap/ssr, which "golara
// bridge:start-ssr" runs.
//
// The dev server listens on VITE_PORT (5173 by default) and fails if the
// port is taken, so the address in public/hot is always right. VITE_HOST
// sets the interface it listens on: "golara dock" sets 0.0.0.0, so the
// browser on the host reaches it through the published port. With
// VITE_HOST the dev server also looks for changed files itself: Docker
// does not report changes in a folder shared from Windows. A
// server.watch in vite.config.js replaces this.
import fs from 'node:fs';
import path from 'node:path';

export default function golara({ input, ssr, publicDirectory = 'public', buildDirectory = 'build', ssrOutputDirectory = 'bootstrap/ssr' }) {
    const hotFile = path.join(publicDirectory, 'hot');
    const port = Number(process.env.VITE_PORT || 5173);
    const origin = `http://localhost:${port}`;
    return {
        name: 'golara',
        config: (config, { command, isSsrBuild }) => isSsrBuild ? {
            publicDir: false,
            build: {
                ssr: ssr ?? config.build?.ssr,
                outDir: ssrOutputDirectory,
                emptyOutDir: true,
                manifest: false,
            },
        } : ({
            base: command === 'build' ? `/${buildDirectory}/` : '',
            publicDir: false,
            build: {
                manifest: 'manifest.json',
                outDir: path.join(publicDirectory, buildDirectory),
                emptyOutDir: true,
                rollupOptions: { input },
            },
            server: {
                host: process.env.VITE_HOST || config.server?.host,
                port,
                strictPort: true,
                origin: config.server?.origin ?? origin,
                watch: config.server?.watch ?? (process.env.VITE_HOST ? {
                    usePolling: true,
                    interval: 300,
                    ignored: ['**/storage/**', '**/*.go'],
                } : undefined),
            },
        }),
        configureServer(server) {
            server.httpServer?.once('listening', () => {
                fs.mkdirSync(publicDirectory, { recursive: true });
                fs.writeFileSync(hotFile, server.config.server.origin ?? origin);
            });
            const clean = () => fs.rmSync(hotFile, { force: true });
            process.on('exit', clean);
            for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) {
                process.on(signal, () => process.exit());
            }
        },
    };
}
