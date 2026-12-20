import js from '@eslint/js';
import globals from 'globals';

export default [
  { ignores: ['src/rive/assets.js', 'src/rive/runtime.js'] },
  js.configs.recommended,
  { files: ["src/fieldwork/*.js"], languageOptions: { sourceType: "script" } },
  { files: ['src/**/*.js'], languageOptions: { globals: { ...globals.browser, WebStudioShell: 'readonly', WebStudioPreview: 'readonly' } } },
  { files: ['scripts/**/*.mjs'], languageOptions: { globals: globals.node } },
  { rules: { 'no-empty': ['error', {allowEmptyCatch:true}], 'no-unused-vars': ['error', { caughtErrorsIgnorePattern: '^_$', argsIgnorePattern: '^_' }] } },
];
