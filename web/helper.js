// Help of the AI in a ticket: a summary, and a conversation about how to solve it. Both stand in the
// history, marked as the AI's, and may be deleted there.
import * as c from './core.js';
import { reload, shown } from './tickets.js';
import { shrink } from './pictures.js';
const { html, icon, api, state, dialog, toast, oops, when } = c;

/** Text with the numbers of tickets as links, and what stands in backticks to copy. */
const linked = (text) => text.split(new RegExp(`(\\b(?:${state.settings.number_pattern})\\b|\`[^\`\\n]+\`)`)).map((part, i) => i % 2 === 0 ? part : part[0] === '`' ? html`<code class="tk-code">${part.slice(1, -1)}</code>` : html`<a class="pk-link" href="/tickets/nr/${encodeURIComponent(part)}" target="_blank" rel="noopener">${part}</a>`);
const stepsOf = (text) => text.split('\n').filter((l) => l.startsWith('- ')).map((l) => l.slice(2));

const isChat = (e) => e.kind === 'ai' && /^Lösungs(suche mit|vorschlag) der KI/.test(e.text);
/** The conversation of an entry. One from before 0.9.1 that nobody answered is only its text. */
const talkOf = (e) => e.chat || [{ own: false, author: 'KI', text: e.text.split('\n').slice(1).join('\n').trim(), created: e.created }];
/** The latest conversation of a ticket, to go on with. */
export const lastChat = (t) => t.events.find(isChat);

/** Files on their way to the AI. drop: they can still be taken out. */
const pending = (files, drop) => html`<div class="tk-pending">${files.map((f, i) => html`<span>${f.url ? html`<img src="${f.url}" alt="${f.file.name}">` : html`<b>${f.file.name}</b>`}${drop ? html`<button type="button" class="pk-iconbtn" data-drop="${i}" aria-label="${f.file.name} entfernen">${icon('x')}</button>` : ''}</span>`)}</div>`;

const helped = html`<span class="pk-badge pk-badge--green">Hat geholfen</span>`;
const bubble = (m, may, choose, solved) => html`<div class="tk-bubble ${m.own ? 'tk-bubble--own' : ''}"><small>${m.author}${m.created ? `, ${when(m.created)}` : ''} ${solved && m.id === solved ? helped : ''}</small>${m.text ? html`<p class="tk-text">${linked(m.text)}</p>` : ''}${m.files?.length ? shown(m.files) : m.text ? '' : html`<p class="pk-muted">Der Anhang wurde gelöscht.</p>`}${m.waiting?.length ? pending(m.waiting) : ''}${may && !m.own && stepsOf(m.text).length ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-steps>${icon('check')} In die Checkliste</button>` : ''}${choose && m.options?.length ? html`<div class="pk-actions">${m.options.map((o) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-say="${o}">${o}</button>`)}</div>` : ''}</div>`;

export async function sumUp(t, button) {
  const label = button.lastChild.textContent;
  let id = 0;
  button.disabled = true;
  button.lastChild.textContent = ' KI denkt nach …';
  try { ({ id } = await api('POST', `/tickets/${t.id}/summary`)); } finally { button.disabled = false; button.lastChild.textContent = label; }
  reload();
  for (let i = 0; i < 40; i++) { // until the page is drawn anew
    await new Promise((r) => { setTimeout(r, 100); });
    const el = document.querySelector(`[data-event="${id}"]`);
    if (el) { el.scrollIntoView({ block: 'center', behavior: 'smooth' }); break; }
  }
  toast('Steht im Verlauf.');
}

// Conversations the AI is summing up right now; their entry says so until it is done.
const summing = new Set(), again = new Set();
// What came of it. A page that was fetched just before is drawn just after, and does not know it yet.
const notes = new Map();
const waiting = html`<span class="pk-spinner" aria-hidden="true"></span> Die KI fasst das Gespräch zusammen …`;

/** Lets the AI write down what came of a conversation. The page may be redrawn or left meanwhile. */
export async function sumUpChat(id) {
  if (!state.settings.ai_chat_note) return;
  if (summing.has(id)) { again.add(id); return; } // it changed meanwhile: once more afterwards
  const place = () => document.querySelector(`[data-event="${id}"] [data-chat-note]`), before = place()?.innerHTML;
  summing.add(id);
  if (place()) place().innerHTML = waiting;
  let text;
  try {
    const got = await api('POST', `/events/${id}/note`);
    if (got.stored) { text = got.text; notes.set(id, got); }
  } catch (error) { oops(error); }
  summing.delete(id);
  if (again.delete(id)) { sumUpChat(id); return; }
  const el = place();
  if (!el) return;
  // only this entry changes: somebody may be writing an answer beside it
  if (text === undefined) { if (before && before !== String(waiting)) el.innerHTML = before; else reload(); return; }
  el.innerHTML = linked(text).map((x) => x instanceof Object ? x : html`${x}`).join('');
  el.closest('[data-event]').querySelector('[data-act=chat-note]')?.remove();
  document.dispatchEvent(new Event('tk-seen'));
}

/** Notes that the latest answer solved the problem, or takes that back. */
export async function setSolved(id, solved) {
  await api('PUT', `/events/${id}/solved`, { solved });
  notes.delete(id);
  toast(solved ? 'Als Lösung festgehalten.' : 'Zurückgenommen.');
}

/** An entry of the AI in the history: what it is stands on top. */
export function entry(e, may) {
  const [head, ...rest] = e.text.split('\n'), talk = isChat(e) ? talkOf(e) : [], known = talk.length && !e.summed && notes.get(e.id);
  const fresh = known && known.last === talk.at(-1).id, summed = e.summed || fresh, note = fresh ? known.text : rest.join('\n').trim();
  // of a conversation: what came of it, as long as nobody summed it up the latest message; the rest is there to open
  return html`<b>${head}</b> ${e.solved ? html`<span class="pk-badge pk-badge--green">Gelöst</span>` : ''}<p class="tk-text" data-chat-note>${summing.has(e.id) ? waiting : linked(talk.length && !summed ? talk.at(-1).text : note)}</p>
    ${talk.length > 1 ? html`<details class="pk-more"><summary>${icon('chevron-down')}Ganzes Gespräch, ${talk.length} Nachrichten</summary><div class="tk-chat">${talk.map((m) => bubble(m, false, false, e.solved))}</div></details>` : ''}
    ${talk.length && (may || e.solved) ? html`<label class="pk-check tk-solved"><input type="checkbox" data-solved="${e.id}"${e.solved ? html` checked` : ''}${may ? '' : html` disabled`}><span>Das hat das Problem gelöst</span></label>` : ''}
    ${may ? html`<div class="pk-actions tk-files">${talk.length ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="chat" data-id="${e.id}">${icon('sparkles')} Weiterfragen</button>${state.settings.ai_chat_note && !summed && !summing.has(e.id) && (talk.length > 2 || e.solved) ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="chat-note" data-id="${e.id}">${icon('list')} Kurz zusammenfassen</button>` : ''}` : ''}
      <button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="drop-ai" data-id="${e.id}">${icon('trash')} Löschen</button></div>` : ''}`;
}

/** Takes steps of a suggestion into the checklist. */
const takeSteps = (t, text) => dialog({
  title: 'In die Checkliste', button: 'Übernehmen', wide: true,
  body: html`<fieldset class="pk-group pk-form__wide"><legend>Welche Schritte?</legend><div class="pk-stack">${stepsOf(text).map((s, i) => html`<label class="pk-check"><input type="checkbox" name="step:${i}" checked><span>${s}</span></label>`)}</div></fieldset>`,
  save: async (f) => {
    const steps = stepsOf(text).filter((_, i) => f[`step:${i}`]);
    if (!steps.length) throw new c.Problem('Wähle mindestens einen Schritt aus.');
    await api('POST', `/tickets/${t.id}/tasks`, { text: steps.join('\n') });
    toast('In die Checkliste übernommen.');
  },
});

const maxFiles = 4; // with one message, as on the server

/** The window for finding a solution together with the AI. entry: a conversation to go on with; without one it begins. */
export function openChat(t, begun) {
  const el = document.createElement('dialog');
  el.className = 'pk-dialog pk-dialog--wide tk-chatbox';
  el.setAttribute('aria-label', 'Lösung suchen mit der KI');
  el.innerHTML = html`<div class="pk-dialog__head"><h2 class="pk-dialog__title">Lösung suchen mit der KI</h2><button type="button" class="pk-iconbtn" data-pk-close aria-label="Schließen">${icon('x')}</button></div>
    <form><div class="pk-dialog__body"><div class="tk-chat" data-log aria-live="polite"></div></div>
    <div class="pk-dialog__foot"><div class="tk-say"><div data-files-in></div><textarea class="pk-input" name="text" rows="2" maxlength="4000" aria-label="Deine Antwort" placeholder="Deine Antwort, oder eine eigene Frage. Screenshots kannst du hier einfügen."></textarea>
      <input type="file" name="files" multiple hidden accept="image/*,text/*,.log,.txt,.csv,.ini,.conf,.cfg,.json,.xml,.yml,.yaml,.reg">
      <div class="pk-actions"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-attach>${icon('clip')} Anhängen</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-say="Das weiß ich nicht.">Weiß ich nicht</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-failed>Hat nicht geholfen</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-anew>Neu anfangen</button><button type="submit" class="pk-btn">Senden</button></div>
      <label class="pk-check"><input type="checkbox" name="solved"><span>Das hat das Problem gelöst<small>Gemeint ist die letzte Nachricht der KI. Hilft später bei ähnlichen Tickets.</small></span></label>
      <small class="pk-help">Prüfe jeden Schritt, bevor du ihn machst. Das Gespräch steht im Verlauf, Kunden sehen es nicht. Text und Anhänge gehen an die KI: keine Passwörter, auch nicht auf Bildern.</small></div></div></form>`;
  const log = el.querySelector('[data-log]'), form = el.querySelector('form'), text = form.elements.text;
  let solved = begun?.solved || 0, id = begun?.id, talk = begun ? talkOf(begun) : [], changed = false, busy = false, files = [];
  const strip = el.querySelector('[data-files-in]');
  const drawFiles = () => { strip.innerHTML = files.length ? pending(files, true) : ''; };
  const release = (list) => { for (const f of list) if (f.url) URL.revokeObjectURL(f.url); };
  const attach = async (list) => {
    if (busy || !id) return;
    for (const file of list) {
      if (files.length >= maxFiles) { oops(new c.Problem(`Höchstens ${maxFiles} Anhänge auf einmal.`)); break; }
      const small = await shrink(file);
      files.push({ file: small, url: small.type.startsWith('image/') ? URL.createObjectURL(small) : '' });
    }
    drawFiles();
    text.focus();
  };
  const draw = (asked, problem, waiting) => {
    log.innerHTML = html`${talk.map((m, i) => bubble(m, true, i === talk.length - 1 && !busy && !asked && !solved, solved))}${asked || waiting ? bubble({ own: true, author: 'Du', text: asked, files: [], waiting }) : ''}${busy ? html`<div class="tk-bubble"><small>KI</small><p><span class="pk-spinner" aria-hidden="true"></span> denkt nach …</p></div>` : ''}
      ${problem ? html`<div class="pk-note pk-note--red" role="alert"><div>${problem}</div>${id ? '' : html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-anew>Noch einmal</button>`}</div>` : ''}`;
    form.elements.solved.checked = !!solved;
    for (const x of form.querySelectorAll('.tk-say :is(button, textarea, input)')) x.disabled = busy || (!id && !('anew' in x.dataset));
    // the latest answer begins where one reads on: right below the question it belongs to
    const own = [...log.querySelectorAll('.tk-bubble--own')].at(-1), box = log.parentElement;
    box.scrollTop = own ? own.offsetTop - log.offsetTop : 0;
    if (busy || problem) box.scrollTop = box.scrollHeight;
  };
  const say = (error) => { if (!(error instanceof c.Problem)) console.error(error); return error instanceof c.Problem ? error.fields.files || error.fields.text || error.message : 'Da ist etwas schiefgegangen.'; };
  const begin = async () => {
    if (id && changed) sumUpChat(id); // the one before is done with
    [id, talk, busy, solved] = [0, [], true, 0];
    draw();
    let problem;
    try {
      const made = (await api('POST', `/tickets/${t.id}/solve`)).id;
      changed = true;
      talk = talkOf((await api('GET', `/tickets/${t.id}`)).events.find((e) => e.id === made));
      id = made;
    } catch (error) { problem = say(error); }
    busy = false;
    draw('', problem);
    if (!el.isConnected) reload(); else if (id) text.focus();
  };
  const send = async (asked) => {
    if (busy || !id || (!asked && !files.length)) return;
    const written = asked === text.value.trim(), sent = files;
    let body = { text: asked };
    if (sent.length) {
      body = new FormData();
      body.append('text', asked);
      for (const f of sent) body.append('files', f.file);
    }
    busy = true;
    if (written) text.value = '';
    files = [];
    drawFiles();
    draw(asked, '', sent.length ? sent : undefined);
    let problem;
    try { talk = await api('POST', `/events/${id}/chat`, body); changed = true; solved = 0; release(sent); } catch (error) { problem = say(error); if (!text.value) text.value = asked; files = sent; drawFiles(); }
    busy = false;
    draw('', problem);
    if (!el.isConnected) reload(); else text.focus();
  };
  form.addEventListener('submit', (e) => { e.preventDefault(); send(text.value.trim()); });
  form.elements.solved.addEventListener('change', async (e) => {
    const on = e.target.checked;
    try { await setSolved(id, on); changed = true; solved = on ? talk.filter((m) => !m.own).at(-1).id : 0; } catch (error) { oops(error); }
    const at = log.parentElement.scrollTop;
    draw();
    log.parentElement.scrollTop = at;
  });
  text.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && matchMedia('(pointer: fine)').matches) { e.preventDefault(); form.requestSubmit(); } });
  form.elements.files.addEventListener('change', async (e) => { const list = [...e.target.files]; e.target.value = ''; await attach(list); });
  el.addEventListener('paste', (e) => {
    const list = [...(e.clipboardData?.files || [])];
    if (!list.length || e.clipboardData.getData('text/plain')) return; // Office puts a picture beside every text
    e.preventDefault();
    attach(list);
  });
  const dragged = (e) => e.dataTransfer?.types.includes('Files');
  el.addEventListener('dragover', (e) => { if (dragged(e)) { e.preventDefault(); el.classList.add('tk-drop'); } });
  el.addEventListener('dragleave', (e) => { if (!el.contains(e.relatedTarget)) el.classList.remove('tk-drop'); });
  el.addEventListener('drop', (e) => { if (!dragged(e)) return; e.preventDefault(); el.classList.remove('tk-drop'); attach([...e.dataTransfer.files]); });
  el.addEventListener('click', async (e) => {
    if (busy) return;
    if (e.target.closest('[data-attach]')) form.elements.files.click();
    const out = e.target.closest('[data-drop]');
    if (out) { release(files.splice(Number(out.dataset.drop), 1)); drawFiles(); text.focus(); }
    if (e.target.closest('[data-anew]')) begin();
    if (e.target.closest('[data-failed]')) { text.value = `Das habe ich gemacht, es hat nicht geholfen. ${text.value}`; text.focus(); }
    const quick = e.target.closest('[data-say]');
    if (quick) send(quick.dataset.say);
    const steps = e.target.closest('[data-steps]');
    if (steps && await takeSteps(t, talk[[...log.querySelectorAll('.tk-bubble')].indexOf(steps.closest('.tk-bubble'))].text)) changed = true;
  });
  el.addEventListener('close', (e) => {
    if (e.target !== el) return;
    el.remove();
    release(files);
    if (!changed) return;
    if (id && !busy && (talk.length > 2 || solved)) sumUpChat(id);
    reload();
  });
  document.body.append(el);
  el.showModal();
  if (begun) { draw(); text.focus(); } else begin();
}
export const solve = (t) => openChat(t, lastChat(t));
