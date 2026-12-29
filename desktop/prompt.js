'use strict';
// 0 and 1: the wallet, whose password exists or is new. 2: the password of Strata itself. 3 and 4: a new one for it, on a
// Linux without a keyring, or because someone wants one.
const q = decodeURIComponent(location.hash.slice(1)), kind = q[0], [title, detail] = q.slice(1).split('\n'), fresh = '134'.includes(kind), app = kind > '1', $ = (id) => document.getElementById(id);
const FORGET = ' It cannot be reset: without it, everything in Strata on this computer is lost.';
document.querySelector('h1').textContent = app ? 'Strata' : title;
if (app) { $('a').placeholder = $('a').ariaLabel = 'Password'; $('note').textContent = title; }
$('detail').textContent = detail || '';
$('why').textContent = kind === '3' ? 'This desktop has no keyring to keep your keys in, so choose a password. Strata asks for it each time it starts.' + FORGET : kind === '4' ? 'Choose a password. Strata asks for it when it starts and after it was locked.' + FORGET
  : app ? 'Enter the password you chose for Strata.' : fresh ? 'Choose a password for this wallet. Every payment asks for it. It cannot be reset: if you forget it, only the recovery phrase brings your coins back.' : detail ? 'Check this. If it is not what you want to do, cancel. Otherwise enter your wallet password.' : 'Enter your wallet password.';
$('b').hidden = !fresh;
document.querySelector('form').addEventListener('submit', (e) => {
  e.preventDefault();
  if (fresh && $('a').value.length < 8) { $('note').textContent = 'Use at least 8 characters.'; return; }
  if (fresh && $('a').value !== $('b').value) { $('note').textContent = 'The two are not the same.'; return; }
  if ($('a').value) Prompt.reply($('a').value);
});
$('no').addEventListener('click', () => Prompt.reply(''));
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') Prompt.reply(''); });
