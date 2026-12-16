import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

// Builds the shared frontend (../frontend) into public/build. `dedupe` makes files outside this directory resolve
// react and Inertia from this app's node_modules.
export default defineConfig({
    plugins: [react()],
    base: '/build/',
    publicDir: false,
    build: {
        outDir: 'public/build',
        emptyOutDir: true,
        manifest: 'manifest.json',
        rollupOptions: { input: '../frontend/src/app.tsx' },
    },
    resolve: { dedupe: ['react', 'react-dom', '@inertiajs/react'] },
});
