import { defineConfig } from 'eslint/config';
import importPlugin from 'eslint-plugin-import-x';
import reactHooks from 'eslint-plugin-react-hooks';
import tsParser from '@typescript-eslint/parser';
import tsPlugin from '@typescript-eslint/eslint-plugin';
import tseslint from 'typescript-eslint';

// SAFETY-CRITICAL RULES - DO NOT REMOVE, DISABLE, OR WEAKEN
// This block is managed by Quality Health as a minimum static-quality baseline.
export default defineConfig([
  {
    files: ['src/**/*.{ts,tsx,js,jsx}'],
    ignores: ['**/*.{test,spec}.*', 'src/test-setup.ts', '**/test-utils/**', '**/features/*/mocks/**'],
    languageOptions: { parser: tsParser, parserOptions: { ecmaFeatures: { jsx: true } } },
    plugins: { 'react-hooks': reactHooks, import: importPlugin },
    settings: { "import/resolver": { typescript: true } },
    rules: {
      'no-restricted-imports': ["error", {
        patterns: [{
          group: ['**/test-utils', '**/test-utils/**', '@/test-utils/*',
            '**/features/*/mocks', '**/features/*/mocks/**', '@/features/*/mocks/*',
            'vitest', '@testing-library/*'],
          message: 'Keep test fixtures out of the production application.',
        }],
      }],
      // CRITICAL: hooks must be enforced to prevent invalid React execution.
      "react-hooks/rules-of-hooks": "error",
      // CRITICAL: module cycles destabilize initialization and state.
      "import/no-cycle": "error",
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    ignores: ['**/*.{test,spec}.*', 'src/test-setup.ts', '**/test-utils/**', '**/features/*/mocks/**'],
    extends: [tseslint.configs.strictTypeChecked],
    languageOptions: {
      parser: tsParser,
      parserOptions: { ecmaFeatures: { jsx: true }, projectService: true },
    },
    plugins: { '@typescript-eslint': tsPlugin },
    rules: {
      // CRITICAL: non-null assertions bypass runtime safety.
      "@typescript-eslint/no-non-null-assertion": "error",
      // CRITICAL: explicit any hides type contract breaks.
      "@typescript-eslint/no-explicit-any": "error",
      // CRITICAL: unsafe member/call/argument/assignment/return checks catch runtime crashes.
      "@typescript-eslint/no-unsafe-member-access": "warn",
      "@typescript-eslint/no-unsafe-call": "warn",
      "@typescript-eslint/no-unsafe-argument": "warn",
      "@typescript-eslint/no-unsafe-assignment": "warn",
      "@typescript-eslint/no-unsafe-return": "warn",
    },
  },
]);
