import react from '@vitejs/plugin-react';
import { scenarioViteConfig } from '../../../packages/react-component-library/tooling/scenario-vite-config.mjs';

// INTEROP-CRITICAL: scenarioViteConfig supplies Vrooli base-path and iframe development routing.
export default scenarioViteConfig([react()], ({ mode }) => ({
  envPrefix: ['VITE_', 'REACT_APP_'],
  test: {
    coverage: {
      include: ['src/**/*.{ts,tsx}', 'src/**/*.{js,jsx}'],
    },
  },
  coverageExclude: ['src/**/*.test.{js,jsx}'],
  // Vite 8 uses Oxc/Rolldown; keep names in the bundle only for perf audits.
  profileKeepNames: false,
  build: mode === 'profile'
    ? { rolldownOptions: { output: { keepNames: true } } }
    : undefined,
}));
