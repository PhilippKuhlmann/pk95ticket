// Help of the AI in a ticket: a summary, and a conversation about how to solve it. Both stand in the
// history, marked as the AI's, and may be deleted there.
import * as c from './core.js';
import { reload } from './tickets.js';
const { html, icon, api, dialog, toast, when } = c;

/** Text with the numbers of tickets as links. */
const linked = (text) => text.split(/(T-\d{4,9})\b/).map((part, i) => i % 2 ? html`<a class="pk-link" href="/tickets/${Number(part.slice(2)) - 1000}" target="_blank" rel="noopener">${part}</a>` : part);
const stepsOf = (text) => text.split('\n').filter((l) => l.startsWith('- ')).map((l) => l.slice(2));

const isChat = (e) => e.kind === 'ai' && e.text.startsWith('Lösungsvorschlag der KI');
/** The conversation of an entry; until somebody answers it is only the first suggestion. */
const talkOf = (e) => e.chat || [{ own: false, author: 'KI', text: e.text.split('\n').slice(1).join('\n').trim(), created: e.created }];
/** The latest conversation of a ticket, to go on with. */
export const lastChat = (t) => t.events.find(isChat);

const bubble = (m, may) => html`<div class="tk-bubble ${m.own ? 'tk-bubble--own' : ''}"><small>${m.author}${m.created ? `, ${when(m.created)}` : ''}</small><p class="tk-text">${linked(m.text)}</p>${may && !m.own && stepsOf(m.text).length ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-steps>${icon('check')} In die Checkliste</button>` : ''}</div>`;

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

/** An entry of the AI in the history: what it is stands on top. */
export function entry(e, may) {
  const [head, ...rest] = e.text.split('\n'), talk = isChat(e) ? talkOf(e) : [], more = talk.slice(1);
  return html`<b>${head}</b><p class="tk-text">${linked(rest.join('\n').trim())}</p>
    ${more.length ? html`<details class="pk-more"><summary>${icon('chevron-down')}Weiteres Gespräch, ${more.length} Nachrichten</summary><div class="tk-chat">${more.map((m) => bubble(m, false))}</div></details>` : ''}
    ${may ? html`<div class="pk-actions tk-files">${talk.length ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="chat" data-id="${e.id}">${icon('sparkles')} Weiterfragen</button>` : ''}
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

/** The window for finding a solution together with the AI. entry: a conversation to go on with; without one it begins. */
export function openChat(t, begun) {
  const el = document.createElement('dialog');
  el.className = 'pk-dialog pk-dialog--wide tk-chatbox';
  el.setAttribute('aria-label', 'Lösung suchen mit der KI');
  el.innerHTML = html`<div class="pk-dialog__head"><h2 class="pk-dialog__title">Lösung suchen mit der KI</h2><button type="button" class="pk-iconbtn" data-pk-close aria-label="Schließen">${icon('x')}</button></div>
    <form><div class="pk-dialog__body"><div class="tk-chat" data-log aria-live="polite"></div></div>
    <div class="pk-dialog__foot"><div class="tk-say"><textarea class="pk-input" name="text" rows="2" maxlength="4000" required aria-label="Deine Antwort" placeholder="Was kam heraus? Oder stell eine Frage."></textarea>
      <div class="pk-actions"><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-failed>Hat nicht geholfen</button><button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-anew>Neu anfangen</button><button type="submit" class="pk-btn">Senden</button></div>
      <small class="pk-help">Prüfe jeden Schritt, bevor du ihn machst. Das Gespräch steht im Verlauf, Kunden sehen es nicht. Schreib keine Passwörter hinein.</small></div></div></form>`;
  const log = el.querySelector('[data-log]'), form = el.querySelector('form'), text = form.elements.text;
  let id = begun?.id, talk = begun ? talkOf(begun) : [], changed = false, busy = false;
  const draw = (asked, problem) => {
    log.innerHTML = html`${talk.map((m) => bubble(m, true))}${asked ? bubble({ own: true, author: 'Du', text: asked }) : ''}${busy ? html`<div class="tk-bubble"><small>KI</small><p><span class="pk-spinner" aria-hidden="true"></span> denkt nach …</p></div>` : ''}
      ${problem ? html`<div class="pk-note pk-note--red" role="alert"><div>${problem}</div>${id ? '' : html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-anew>Noch einmal</button>`}</div>` : ''}`;
    for (const x of form.querySelectorAll('.tk-say :is(button, textarea)')) x.disabled = busy || (!id && !('anew' in x.dataset));
    log.lastElementChild?.scrollIntoView({ block: talk.length > 1 || busy ? 'end' : 'nearest' });
  };
  const say = (error) => { if (!(error instanceof c.Problem)) console.error(error); return error instanceof c.Problem ? error.message : 'Da ist etwas schiefgegangen.'; };
  const begin = async () => {
    [id, talk, busy] = [0, [], true];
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
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    const asked = text.value.trim();
    if (busy || !id || !asked) return;
    busy = true;
    text.value = '';
    draw(asked);
    let problem;
    try { talk = await api('POST', `/events/${id}/chat`, { text: asked }); changed = true; } catch (error) { problem = say(error); text.value = asked; }
    busy = false;
    draw('', problem);
    if (!el.isConnected) reload(); else text.focus();
  });
  text.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && matchMedia('(pointer: fine)').matches) { e.preventDefault(); form.requestSubmit(); } });
  el.addEventListener('click', async (e) => {
    if (busy) return;
    if (e.target.closest('[data-anew]')) begin();
    if (e.target.closest('[data-failed]')) { text.value = `Das habe ich gemacht, es hat nicht geholfen. ${text.value}`; text.focus(); }
    const steps = e.target.closest('[data-steps]');
    if (steps && await takeSteps(t, talk[[...log.querySelectorAll('.tk-bubble')].indexOf(steps.closest('.tk-bubble'))].text)) changed = true;
  });
  el.addEventListener('close', (e) => { if (e.target !== el) return; el.remove(); if (changed) reload(); });
  document.body.append(el);
  el.showModal();
  if (begun) { draw(); text.focus(); } else begin();
}
export const solve = (t) => openChat(t, lastChat(t));
