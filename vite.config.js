import { defineConfig } from 'vite';
import { viteStaticCopy } from 'vite-plugin-static-copy';

const proxy = {
  '/api': {
    target: process.env.DESK_API_TARGET || 'http://127.0.0.1:8080',
    changeOrigin: false, // Keep the browser-facing Host for the API's origin check.
  },
};
export default defineConfig(({ mode }) => ({
  server: { proxy },
  // Playwright mocks /api. Late pagehide saves must never reach the user's library.
  preview: { proxy: mode === 'test' ? {} : proxy },
  build: { rollupOptions: { input: { desk: 'index.html', deskRedirect: 'desk/index.html' } } },
  plugins: [viteStaticCopy({ targets: [
    ...['cmaps', 'standard_fonts', 'wasm', 'iccs', 'LICENSE'].map(name => ({
      src: `node_modules/pdfjs-dist/${name}`, dest: 'pdf-assets', rename: { stripBase: 2 },
    })),
    ...['marked', 'dompurify', 'katex'].map(name => ({
      src: `node_modules/${name}/LICENSE`, dest: 'licenses', rename: { stripBase: true, name: `${name}.txt` },
    })),
  ] })],
}));
