import { createHash } from 'node:crypto';
import { readFileSync, readdirSync } from 'node:fs';
import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// Writes /sw.js with the list of files this build produced, so the service
// worker can keep them for opening the dashboard offline. Its name must not
// change between builds, and its contents must whenever a file does.
function serviceWorker() {
  return {
    name: 'byteboard-service-worker',
    apply: 'build',
    generateBundle(_, bundle) {
      // Fonts for other scripts are fetched when a page needs them, not kept up front.
      const wanted = (f) => f !== 'index.html' && (!f.endsWith('.woff2') || /-latin-wght-normal/.test(f));
      const built = Object.keys(bundle).filter(wanted).map((f) => '/' + f);
      const copied = readdirSync('public').map((f) => '/' + f); // icons and the manifest
      const files = ['/', ...built, ...copied].sort();
      const page = bundle['index.html']?.source ?? '';
      const version = createHash('sha256').update(files.join('\n')).update(String(page)).digest('hex').slice(0, 12);
      const source = readFileSync('src/sw.js', 'utf8')
        .replace('__FILES__', JSON.stringify(files))
        .replace('__VERSION__', JSON.stringify(version));
      this.emitFile({ type: 'asset', fileName: 'sw.js', source });
    },
  };
}

// The dashboard builds into ../public, which the Go server serves. In
// development, `npm run dev` serves it and passes API calls to a running
// server (API=http://host:port to point somewhere else).
export default defineConfig({
  plugins: [svelte(), serviceWorker()],
  build: { outDir: '../public', emptyOutDir: true, target: 'es2022' },
  server: { proxy: { '/api': process.env.API || 'http://localhost:3000' } },
});
