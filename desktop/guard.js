'use strict';
// Loaded first. Another program on this computer could start Strata with a debugger attached and act as its window, or have
// it run a script of its own. The fuses in package.json switch off what Node offers for that; this refuses what Chromium does.
const { app } = require('electron');
const REFUSED = /^--?(remote-debugging|remote-allow|inspect|js-flags|load-extension|disable-extensions-except|disable-web-security|host-rules|auto-open-devtools|enable-automation|[a-z-]*-cmd-prefix|[a-z-]*-launcher)/i;
if (app.isPackaged && process.argv.slice(1).some((a) => REFUSED.test(a))) {
  process.stderr.write('Strata does not start with that option.\n');
  process.exit(1);
}
