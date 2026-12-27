// Bundles the engine into the app. REAL=1 is the only thing that lets it touch real money.
import { build } from 'esbuild';
await build({ entryPoints: ['page.js'], bundle: true, minify: true, format: 'iife', target: 'chrome70', legalComments: 'none',
  define: { REAL_MONEY: process.env.REAL === '1' ? 'true' : 'false' }, outfile: process.env.OUT || '../assets/vault/engine.js' });
