'use strict';
const q = decodeURIComponent(location.hash.slice(1)), fresh = q[0] === '1', $ = (id) => document.getElementById(id);
document.querySelector('h1').textContent = q.slice(1);
$('why').textContent = fresh ? 'Choose a password for this wallet. Every payment asks for it. It cannot be reset: if you forget it, only the recovery phrase brings your coins back.' : 'Enter your wallet password.';
$('b').hidden = !fresh;
document.querySelector('form').addEventListener('submit', (e) => {
  e.preventDefault();
  if (fresh && $('a').value.length < 8) { $('note').textContent = 'Use at least 8 characters.'; return; }
  if (fresh && $('a').value !== $('b').value) { $('note').textContent = 'The two are not the same.'; return; }
  if ($('a').value) Prompt.reply($('a').value);
});
$('no').addEventListener('click', () => Prompt.reply(''));
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') Prompt.reply(''); });
