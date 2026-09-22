// Vitest's bundled Vite config loader writes into node_modules. The challenge
// runner symlinks node_modules to the read-only source, so use Vite's runner
// loader instead. This changes only config loading, not test execution.
if (process.argv[1]?.includes('vitest')) {
  process.argv.push('--configLoader=runner');
}
