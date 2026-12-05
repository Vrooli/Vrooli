import { defineConfig } from 'vitest/config';

export default defineConfig({
    test: {
        environment: 'jsdom',
        setupFiles: ['./src/test-setup.js'],
        coverage: {
            provider: 'v8',
            reporter: ['text', 'json-summary', 'json', 'lcov'],
            include: ['script.js', 'bridge-init.js', 'server.js'],
            reportOnFailure: true
        }
    }
});
