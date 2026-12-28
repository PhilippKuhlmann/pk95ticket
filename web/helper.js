// Help of the AI in a ticket: a way to solve it, and a summary. Nothing of it is kept by itself.
import * as c from './core.js';
const { html, icon, api, dialog, toast } = c;

/** Runs a call of the AI with the button telling so. */
export async function asking(button, run) {
  const label = button.lastChild.textContent;
  button.disabled = true;
  button.lastChild.textContent = ' KI denkt nach …';
  try { return await run(); } finally { button.disabled = false; button.lastChild.textContent = label; }
}

export async function solve(t, button) {
  const r = await asking(button, () => api('POST', `/tickets/${t.id}/solve`));
  let as = '';
  return dialog({
    title: 'Vorschlag der KI', wide: true, button: 'In die Checkliste',
    body: html`<div class="pk-note pk-note--slim pk-form__wide">${icon('info')}<div>Ein Vorschlag, keine Anleitung. Prüfe jeden Schritt, bevor du ihn machst.</div></div>
      <p class="tk-text pk-form__wide">${r.assessment}</p>
      ${r.steps.length ? html`<fieldset class="pk-group pk-form__wide"><legend>Schritte</legend><div class="pk-stack">${r.steps.map((s, i) => html`<label class="pk-check"><input type="checkbox" name="step:${i}" checked><span>${s}</span></label>`)}</div></fieldset>` : ''}
      ${r.cases.length ? html`<p class="pk-form__wide">Stützt sich auf ${r.cases.map((x, i) => html`${i ? ', ' : ''}<a class="pk-link" href="/tickets/${x.id}" target="_blank" rel="noopener">${x.number} ${x.title}</a>`)}</p>` : ''}
      <div class="pk-actions pk-form__wide"><button type="submit" class="pk-btn pk-btn--plain" value="note">Als interne Notiz speichern</button></div>`,
    ready: (el) => el.querySelector('form').addEventListener('submit', (e) => { as = e.submitter?.value || 'list'; }, true),
    save: async (f) => {
      const steps = r.steps.filter((_, i) => f[`step:${i}`]);
      if (as === 'note') await api('POST', `/tickets/${t.id}/notes`, { text: `Vorschlag der KI:\n${r.assessment}${steps.length ? `\n\n- ${steps.join('\n- ')}` : ''}` });
      else if (steps.length) await api('POST', `/tickets/${t.id}/tasks`, { text: steps.join('\n') });
      else throw new c.Problem('Wähle mindestens einen Schritt aus.');
      toast(as === 'note' ? 'Als Notiz gespeichert.' : 'In die Checkliste übernommen.');
    },
  });
}

export async function sumUp(t, button) {
  const r = await asking(button, () => api('POST', `/tickets/${t.id}/summary`));
  return dialog({
    title: `${t.number} in Kürze`, button: 'Als interne Notiz speichern', body: html`<p class="tk-text pk-form__wide">${r.text}</p>`,
    save: async () => { await api('POST', `/tickets/${t.id}/notes`, { text: `Zusammenfassung der KI:\n${r.text}` }); toast('Als Notiz gespeichert.'); },
  });
}
