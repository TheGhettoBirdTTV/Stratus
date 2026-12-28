'use strict';
// 0 and 1: the wallet, whose password exists or is new. 2 and 3: the same for Strata itself, on a Linux without a keyring.
const q = decodeURIComponent(location.hash.slice(1)), fresh = q[0] === '1' || q[0] === '3', app = q[0] > '1', $ = (id) => document.getElementById(id);
document.querySelector('h1').textContent = app ? 'Strata' : q.slice(1);
if (app) { $('a').placeholder = $('a').ariaLabel = 'Password'; $('note').textContent = q.slice(1); }
$('why').textContent = app ? fresh ? 'This desktop has no keyring to keep your keys in, so choose a password. Strata asks for it each time it starts. It cannot be reset: without it, everything in Strata on this computer is lost.' : 'Enter the password you chose for Strata.' : fresh ? 'Choose a password for this wallet. Every payment asks for it. It cannot be reset: if you forget it, only the recovery phrase brings your coins back.' : 'Enter your wallet password.';
$('b').hidden = !fresh;
document.querySelector('form').addEventListener('submit', (e) => {
  e.preventDefault();
  if (fresh && $('a').value.length < 8) { $('note').textContent = 'Use at least 8 characters.'; return; }
  if (fresh && $('a').value !== $('b').value) { $('note').textContent = 'The two are not the same.'; return; }
  if ($('a').value) Prompt.reply($('a').value);
});
$('no').addEventListener('click', () => Prompt.reply(''));
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') Prompt.reply(''); });
