import react from '@vitejs/plugin-react';
import { scenarioViteConfig } from '../../../packages/react-component-library/tooling/scenario-vite-config.mjs';

export default scenarioViteConfig([react()], {
  envPrefix: ['VITE_', 'REACT_APP_'],
  test: {
    coverage: {
      include: ['src/**/*.{ts,tsx}', 'src/**/*.{js,jsx}'],
    },
  },
  coverageExclude: ['src/**/*.test.{js,jsx}'],
});
