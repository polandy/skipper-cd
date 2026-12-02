// ESLint for the Playwright suite's TS; dev-only. .mjs keeps ESM without "type": "module", which would change how Playwright transpiles specs (they use __dirname).
// no-floating-promises earns this config: a forgotten `await` makes a test vacuously green. It needs type information, hence the type-checked preset.
import eslint from '@eslint/js';
import tseslint from 'typescript-eslint';

export default tseslint.config(
  {
    ignores: [
      'node_modules/',
      'playwright-report/',
      'test-results/',
      '__screenshots__/',
      'eslint.config.mjs', // this file: outside the tsconfig the typed rules use
    ],
  },
  eslint.configs.recommended,
  ...tseslint.configs.recommendedTypeChecked,
  {
    languageOptions: {
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      // Harness edges (spawn, shell) handle `any` explicitly; unsafe-* would flag deliberate boundaries, not mistakes.
      '@typescript-eslint/no-unsafe-assignment': 'off',
      '@typescript-eslint/no-unsafe-member-access': 'off',
      '@typescript-eslint/no-unsafe-argument': 'off',
      '@typescript-eslint/no-unsafe-call': 'off',
      '@typescript-eslint/no-unsafe-return': 'off',
      // catch (_) is this suite's ignore idiom, matching internal/ui/static.
      '@typescript-eslint/no-unused-vars': ['error', { caughtErrorsIgnorePattern: '^_' }],
      // Playwright reads a fixture's destructuring pattern for its dependency graph; `async ({}, use)` declares none.
      'no-empty-pattern': 'off',
    },
  },
);
