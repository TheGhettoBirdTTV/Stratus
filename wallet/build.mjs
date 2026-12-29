// Bundles the engine into the app.
import { build } from 'esbuild';
await build({ entryPoints: ['page.js'], bundle: true, minify: true, format: 'iife', target: 'chrome70', legalComments: 'none', outfile: process.env.OUT || '../assets/vault/engine.js' });
