import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

/** Name of the npm package a module id belongs to (works for pnpm's nested node_modules layout), or null. */
function packageOf(id: string): string | null {
  const marker = 'node_modules/';
  const normalized = id.replace(/\\/g, '/');
  const index = normalized.lastIndexOf(marker);
  if (index === -1) return null;
  const parts = normalized.slice(index + marker.length).split('/');
  return parts[0].startsWith('@') ? `${parts[0]}/${parts[1]}` : parts[0];
}

const VENDOR_PACKAGES = new Set(['react', 'react-dom', 'scheduler', 'react-router', 'react-router-dom']);
const MOTION_PACKAGES = new Set(['motion', 'framer-motion', 'motion-dom', 'motion-utils']);

function manualChunks(id: string): string | undefined {
  const pkg = packageOf(id);
  if (!pkg) return undefined;
  if (VENDOR_PACKAGES.has(pkg)) return 'vendor';
  if (pkg.startsWith('@tanstack/')) return 'query';
  if (MOTION_PACKAGES.has(pkg)) return 'motion';
  return undefined; // lucide-react and everything else stays with the code that imports it
}

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: process.env.VITE_API_PROXY || 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
      '/skills': {
        target: process.env.VITE_API_PROXY || 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
    },
  },
  build: {
    target: 'es2022',
    sourcemap: false,
    rollupOptions: {
      output: {
        manualChunks,
      },
    },
  },
});
