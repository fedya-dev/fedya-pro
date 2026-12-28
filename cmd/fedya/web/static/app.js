'use strict';
const $ = (id) => document.getElementById(id);
const cfg = document.body.dataset;
let current = '';

function post(action, fields) {
  const form = document.createElement('form');
  form.method = 'post';
  form.action = action;
  for (const [name, value] of Object.entries({ ...fields, back: cfg.back })) {
    const input = document.createElement('input');
    input.type = 'hidden';
    input.name = name;
    input.value = value;
    form.append(input);
  }
  document.body.append(form);
  form.submit();
}

async function preview(row) {
  const { url, kind, name } = row.dataset;
  const tags = { image: 'img', pdf: 'iframe', video: 'video', audio: 'audio', text: 'pre' };
  const el = document.createElement(tags[kind]);
  $('ptitle').textContent = name;
  $('popen').href = url;
  $('pbody').replaceChildren(el);
  $('preview').showModal();
  if (kind === 'text') {
    // само първите 200 KB, за да не блокира браузърът
    try {
      const r = await fetch(url, { headers: { Range: 'bytes=0-204799' } });
      el.textContent = r.ok ? await r.text() : r.status === 416 ? '' : cfg.error + ': ' + r.status;
    } catch (e) {
      el.textContent = cfg.error;
    }
    return;
  }
  if (kind === 'video' || kind === 'audio') el.controls = true;
  el.src = url;
}

$('preview').addEventListener('close', () => $('pbody').replaceChildren());

document.addEventListener('click', (ev) => {
  const btn = ev.target.closest('[data-act]');
  if (!btn) return;
  const row = btn.closest('tr');
  const { rel, name } = row.dataset;
  switch (btn.dataset.act) {
    case 'preview':
      preview(row);
      break;
    case 'link':
      current = rel;
      $('linkinfo').textContent = name;
      $('linkurl').hidden = $('linkcopy').hidden = true;
      $('linkdlg').showModal();
      break;
    case 'rename': {
      const next = prompt(cfg.newname, name);
      if (next && next !== name) post('/-/rename', { path: rel, name: next });
      break;
    }
    case 'delete':
      if (confirm(cfg.confirm + ' „' + name + '“?')) post('/-/delete', { path: rel });
      break;
  }
});

for (const btn of document.querySelectorAll('[data-exp]')) {
  btn.addEventListener('click', async () => {
    try {
      const r = await fetch('/-/link', { method: 'POST', body: new URLSearchParams({ path: current, e: btn.dataset.exp }) });
      if (!r.ok) throw new Error(r.status);
      const data = await r.json();
      $('linkinfo').textContent = cfg.valid + ' ' + data.expires;
      $('linkurl').value = data.url;
      $('linkurl').hidden = $('linkcopy').hidden = false;
      $('linkurl').select();
    } catch (e) {
      $('linkinfo').textContent = cfg.error + ': ' + e.message;
    }
  });
}

$('linkcopy').addEventListener('click', () => {
  $('linkurl').select();
  // navigator.clipboard липсва при обикновен HTTP
  if (navigator.clipboard) navigator.clipboard.writeText($('linkurl').value);
  else document.execCommand('copy');
});

const upform = $('upform');
if (upform) {
  for (const type of ['dragover', 'drop']) {
    document.addEventListener(type, (ev) => {
      ev.preventDefault();
      if (type === 'drop' && ev.dataTransfer.files.length) {
        $('fileinput').files = ev.dataTransfer.files;
        upform.requestSubmit();
      }
    });
  }
}
