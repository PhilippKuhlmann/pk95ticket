// Help of the AI in a ticket: a way to solve it, and a summary. Both go into the history, marked as
// the AI's, and may be deleted there.
import * as c from './core.js';
import { reload } from './tickets.js';
const { html, icon, api, dialog, toast } = c;

/** Asks the AI and shows its entry in the history. */
async function ask(t, button, path) {
  const label = button.lastChild.textContent;
  let id = 0;
  button.disabled = true;
  button.lastChild.textContent = ' KI denkt nach …';
  try { ({ id } = await api('POST', `/tickets/${t.id}/${path}`)); } finally { button.disabled = false; button.lastChild.textContent = label; }
  reload();
  for (let i = 0; i < 40; i++) { // until the page is drawn anew
    await new Promise((r) => { setTimeout(r, 100); });
    const entry = document.querySelector(`[data-event="${id}"]`);
    if (entry) { entry.scrollIntoView({ block: 'center', behavior: 'smooth' }); break; }
  }
  toast('Steht im Verlauf.');
}
export const solve = (t, button) => ask(t, button, 'solve');
export const sumUp = (t, button) => ask(t, button, 'summary');

/** Text with the numbers of tickets as links. */
const linked = (text) => text.split(/(T-\d{4,9})\b/).map((part, i) => i % 2 ? html`<a class="pk-link" href="/tickets/${Number(part.slice(2)) - 1000}">${part}</a>` : part);
const stepsOf = (e) => e.text.split('\n').filter((l) => l.startsWith('- ')).map((l) => l.slice(2));

/** An entry of the AI: what it is stands on top. */
export function entry(e, may) {
  const [head, ...rest] = e.text.split('\n');
  return html`<b>${head}</b><p class="tk-text">${linked(rest.join('\n').trim())}</p>${may ? html`<div class="pk-actions tk-files">${stepsOf(e).length ? html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="steps" data-id="${e.id}">${icon('check')} In die Checkliste</button>` : ''}
    <button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-act="drop-ai" data-id="${e.id}">${icon('trash')} Löschen</button></div>` : ''}`;
}

/** Takes steps of a suggestion into the checklist. */
export const takeSteps = (t, e) => dialog({
  title: 'In die Checkliste', button: 'Übernehmen', wide: true,
  body: html`<fieldset class="pk-group pk-form__wide"><legend>Welche Schritte?</legend><div class="pk-stack">${stepsOf(e).map((s, i) => html`<label class="pk-check"><input type="checkbox" name="step:${i}" checked><span>${s}</span></label>`)}</div></fieldset>`,
  save: async (f) => {
    const steps = stepsOf(e).filter((_, i) => f[`step:${i}`]);
    if (!steps.length) throw new c.Problem('Wähle mindestens einen Schritt aus.');
    await api('POST', `/tickets/${t.id}/tasks`, { text: steps.join('\n') });
    toast('In die Checkliste übernommen.');
  },
});
