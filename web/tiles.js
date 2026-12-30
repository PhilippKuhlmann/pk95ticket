// Arranging the page of the day: tiles lie freely in a grid, are moved and pulled to any size, and one can make new ones.
import * as c from './core.js';
import { reload, states } from './tickets.js';
import { columns, change, free, reading, sequence, settle } from './grid.js';
const { html, icon, api, state, can, field, input, select, dialog, toast, oops } = c;

const row = 40, gap = 12; // as in the style sheet
export const place = (t, i) => `--x: ${t.x}; --y: ${t.y}; --w: ${t.w}; --h: ${t.h}; order: ${i}`;

/** Numbers of the day that are no tickets. */
export const numbers = { today: 'Heute erfasst', week: 'Diese Woche erfasst', missing: 'Fehlende Zeit, letzte 7 Tage', balance: 'Mehr oder weniger im Monat', dates: 'Termine heute' };
const tones = [['', 'Ohne'], ['blue', 'Blau'], ['green', 'Grün'], ['yellow', 'Gelb'], ['red', 'Rot']];
const presets = () => [
  { title: 'Offene Tickets', query: '', tone: 'blue' }, { title: 'Meine Tickets', query: `assignee=${state.user.id}`, tone: 'blue' }, { title: 'Dringend', query: 'priority=urgent', tone: 'red' }, { title: 'Überfällig', query: 'state=overdue', tone: 'red' },
  { title: 'Ohne Zuständigen', query: 'assignee=-1', tone: 'yellow' }, { title: 'Wartet', query: 'state=waiting', tone: '' }, { title: 'Heute erfasst', source: 'today', tone: 'green' }, { title: 'Fehlende Zeit', source: 'missing', tone: 'yellow' },
].filter((p) => can('work', 'plan') || p.source !== 'missing').map((p) => ({ source: 'tickets', show: 'count', query: '', ...p }));

/** The form of a tile one makes: a number or a list, of what, and how it looks. Resolves to it, or to nothing. */
async function build(v) {
  const [customers, users] = await Promise.all([api('GET', '/customers'), api('GET', '/users')]), q = new URLSearchParams(v?.query || '');
  let made = null;
  const query = (f) => { const p = new URLSearchParams(); for (const k of ['assignee', 'customer', 'priority', 'q']) if (f[k] && f[k] !== '0') p.set(k, f[k]); if (f.state && f.state !== 'open') p.set('state', f.state); return String(p); };
  // what it is about, if nobody gives it a name
  const named = (f) => f.source !== 'tickets' ? numbers[f.source] : [f.priority && c.nameIn(c.priorities, f.priority), f.state === 'open' ? (f.priority ? '' : 'Offene Tickets') : c.nameIn(states, f.state), f.assignee === '-1' ? 'ohne Zuständigen' : f.assignee ? users.find((u) => String(u.id) === f.assignee)?.name : '', customers.find((x) => String(x.id) === f.customer)?.name, f.q].filter(Boolean).join(', ').slice(0, 60);
  await dialog({
    title: v ? 'Kachel ändern' : 'Eigene Kachel', button: v ? 'Übernehmen' : 'Hinzufügen', wide: true,
    body: html`${field('Zeigt', select('show', [['count', 'Eine Zahl'], ['list', 'Eine Liste']], v?.show || 'count'))}${field('Was?', select('source', [['tickets', 'Tickets'], ...Object.entries(numbers)], v?.source || 'tickets'))}
      <fieldset class="pk-group pk-form__wide" data-filter><legend>Welche Tickets?</legend><div class="pk-form">${field('Status', select('state', states, q.get('state') || 'open'))}${field('Priorität', select('priority', [['', 'Jede'], ...c.priorities], q.get('priority') || ''))}
        ${field('Zuständig', select('assignee', [['', 'Alle'], [state.user.id, `${state.user.name} (ich)`], ['-1', 'Niemand'], ...users.filter((u) => u.active && u.id !== state.user.id).map((u) => [u.id, u.name])], q.get('assignee') || ''))}${field('Kunde', select('customer', [['', 'Alle Kunden'], ...customers.filter((x) => !x.archived).map((x) => [x.id, x.name, x.number])], q.get('customer') || ''))}
        ${field('Nur mit diesen Wörtern', input('q', q.get('q') || '', { maxlength: 100 }), { wide: true })}</div></fieldset>
      ${field('Name der Kachel', input('title', v?.title || '', { maxlength: 60 }))}${field('Farbe', select('tone', tones, v?.tone || ''))}
      <p class="pk-help pk-form__wide" role="status" data-now></p>`,
    ready: (el) => {
      const form = el.querySelector('form'), f = form.elements, now = el.querySelector('[data-now]');
      let run = 0;
      const look = async () => {
        const mine = ++run, x = c.values(form), tickets = x.source === 'tickets';
        el.querySelector('[data-filter]').hidden = !tickets;
        f.show.disabled = !tickets;
        if (!tickets && f.show.value !== 'count') { f.show.value = 'count'; f.show.dispatchEvent(new Event('change', { bubbles: true })); }
        f.title.placeholder = named(x);
        now.textContent = '';
        if (!tickets) return;
        try { const { count } = await api('GET', '/tickets/count?' + query(x)); if (mine === run) now.textContent = count === 1 ? 'Im Moment ist es ein Ticket.' : `Im Moment sind es ${count} Tickets.`; } catch { /* only a help */ }
      };
      form.addEventListener('change', look);
      f.q.addEventListener('input', c.later(look));
      look();
    },
    save: async (f) => { made = { key: v?.key, title: f.title || named({ ...f, show: 'count' }), show: f.source === 'tickets' ? f.show : 'count', source: f.source, query: f.source === 'tickets' ? query(f) : '', tone: f.tone }; },
  });
  return made;
}

/** The two columns of old as a grid: every tile where it stands now, and as high as it is now. */
function measured(page) {
  const list = [];
  page.querySelectorAll('[data-column]').forEach((column, i) => {
    let y = 0;
    for (const el of column.querySelectorAll('[data-tile]:not([hidden])')) {
      const h = Math.min(14, Math.max(2, Math.ceil((el.offsetHeight + gap) / (row + gap))));
      list.push({ key: el.dataset.tile, x: i ? 7 : 0, y, w: i ? 5 : 7, h });
      y += h;
    }
  });
  return settle(list);
}

const bar = (title, own) => html`<div class="tk-tilebar"><button type="button" class="pk-iconbtn tk-grip" data-grip aria-label="${title} verschieben, mit den Pfeiltasten; mit Umschalt die Größe ändern">${icon('menu')}</button><b>${title}</b>
  <span class="pk-actions"><button type="button" class="pk-iconbtn tk-stacked" data-do="up" aria-label="${title} nach oben">${icon('chevron-up')}</button><button type="button" class="pk-iconbtn tk-stacked" data-do="down" aria-label="${title} nach unten">${icon('chevron-down')}</button>${own ? html`<button type="button" class="pk-iconbtn" data-do="edit" aria-label="${title} ändern">${icon('pencil')}</button>` : ''}<button type="button" class="pk-iconbtn pk-iconbtn--red" data-do="off" aria-label="${title} entfernen">${icon('x')}</button></span></div>`;

/** Turns the page into one that can be arranged. draw(key) resolves to what is in a tile, define(own) makes one of a description. */
export function arrange(page, { layout, tiles, draw, define }) {
  const box = page.querySelector('.tk-daybox'), old = [...box.querySelectorAll('[data-tile]')];
  let list = layout?.tiles?.length ? settle(layout.tiles.filter((t) => tiles[t.key])) : measured(page), own = [...(layout?.own || [])], home = !!layout?.home, phone = layout?.phone || null;
  page.classList.add('tk-arrange'); // pages that are being arranged do not refresh themselves
  const grid = document.createElement('div');
  grid.className = 'tk-grid';
  const tileOf = (key) => [...grid.children].find((x) => x.dataset.tile === key), stacked = () => getComputedStyle(grid).gridTemplateColumns.split(' ').length < columns;
  const apply = () => { const order = sequence(list, phone); list.forEach((t) => { tileOf(t.key).style.cssText = place(t, order.indexOf(t.key)); }); };
  const dress = (tile, inner) => {
    const key = tile.dataset.tile, body = document.createElement('div');
    body.className = 'tk-tilebody';
    body.inert = true;
    if (typeof inner === 'string') body.innerHTML = inner; else body.append(...inner);
    if (!body.textContent.trim()) body.innerHTML = html`<section class="pk-panel"><p class="pk-muted">Gerade leer</p></section>`;
    tile.innerHTML = bar(tiles[key].title, key.startsWith('own:'));
    tile.className = `tk-tile${tiles[key].small ? ' tk-small' : ''}`;
    tile.append(body);
    tile.insertAdjacentHTML('beforeend', html`<span class="tk-corner" data-size aria-hidden="true"></span>`);
  };
  // numbers stand side by side at the top, everything else where there is room
  const line = (now, key, w, h) => {
    const last = reading(now.filter((t) => tiles[t.key].small)).at(-1), beside = last && last.x + last.w + w <= columns;
    return change([...now, { key, x: 0, y: 0, w, h }], key, !last ? { x: 0, y: 0 } : beside ? { x: last.x + last.w, y: last.y } : { x: 0, y: last.y + last.h });
  };
  const add = async (key, w, h) => {
    const tile = document.createElement('div');
    tile.dataset.tile = key;
    list = tiles[key].small ? line(list, key, w, h) : [...list, { key, ...free(list, w, h) }];
    grid.append(tile);
    dress(tile, '');
    apply();
    drawTray();
    dress(tile, String(await draw(key)));
    tile.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  };
  for (const t of list) {
    const tile = old.find((x) => x.dataset.tile === t.key);
    const inner = [...tile.childNodes];
    grid.append(tile);
    tile.hidden = false;
    dress(tile, inner);
  }
  box.replaceChildren(grid);
  apply();

  const head = page.querySelector('.pk-pagehead'), tray = document.createElement('section');
  head.querySelector('p').textContent = 'Zieh Kacheln an ihren Platz und an der Ecke unten rechts auf ihre Größe';
  head.querySelector('.pk-actions').innerHTML = html`${layout ? html`<button type="button" class="pk-btn pk-btn--plain" data-end="reset">${icon('refresh')} Wie am Anfang</button>` : ''}<button type="button" class="pk-btn pk-btn--plain" data-end="cancel">Abbrechen</button><button type="button" class="pk-btn" data-end="save">${icon('check')} Fertig</button>`;
  tray.className = 'pk-panel tk-tray';
  head.after(tray);
  const drawTray = () => {
    const rest = Object.entries(tiles).filter(([k]) => !k.startsWith('own:') && !list.some((t) => t.key === k)), chip = ([k, t]) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-add="${k}">${icon('plus')} ${t.title}</button>`;
    const views = rest.filter(([k]) => k.startsWith('view:')), others = rest.filter(([k]) => !k.startsWith('view:')), quick = presets().map((p, i) => [p, i]).filter(([p]) => !own.some((o) => o.title === p.title));
    tray.innerHTML = html`<div class="tk-traypart"><b>Zahlen</b><div class="pk-actions">${quick.map(([p, i]) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-quick="${i}">${icon('plus')} ${p.title}</button>`)}<button type="button" class="pk-btn pk-btn--small" data-build>${icon('pencil')} Eigene Kachel bauen</button></div></div>
      ${others.length ? html`<div class="tk-traypart"><b>Fertige Kacheln</b><div class="pk-actions">${others.map(chip)}</div></div>` : ''}${views.length ? html`<div class="tk-traypart"><b>Deine Ansichten</b><div class="pk-actions">${views.map(chip)}</div></div>` : ''}
      <label class="pk-check"><input type="checkbox" data-home${home ? html` checked` : ''}><span>Nach dem Anmelden hier beginnen</span></label><p class="pk-help tk-stacked">Hier ordnest du mit den Pfeilen, das gilt nur fürs Handy. Platz, Breite und Höhe für den großen Bildschirm stellst du am Computer ein.</p>`;
  };
  drawTray();

  const addOwn = async (v) => {
    v = { ...v, key: `own:${1 + Math.max(0, ...own.map((o) => Number(o.key.slice(4))))}` };
    own = [...own, v];
    tiles[v.key] = define(v);
    await add(v.key, ...(v.show === 'list' ? [6, 6] : [3, 2]));
  };
  const around = (key, by) => { phone = sequence(list, phone); const i = phone.indexOf(key), to = i + by; if (to >= 0 && to < phone.length) [phone[i], phone[to]] = [phone[to], phone[i]]; }; // on a phone; the grid stays as it is
  const deeds = {
    up: (key) => { around(key, -1); apply(); }, down: (key) => { around(key, 1); apply(); },
    off: (key) => { list = settle(list.filter((t) => t.key !== key)); own = own.filter((o) => o.key !== key); tileOf(key).remove(); if (key.startsWith('own:')) delete tiles[key]; apply(); drawTray(); },
    edit: async (key) => { const v = await build(own.find((o) => o.key === key)); if (!v) return; own = own.map((o) => o.key === key ? v : o); tiles[key] = define(v); dress(tileOf(key), String(await draw(key))); apply(); drawTray(); },
  };
  const ends = {
    cancel: async () => true,
    reset: async () => { if (!await window.pk95ui.confirm({ title: 'Wie am Anfang?', text: 'Deine Anordnung und deine eigenen Kacheln gehen verloren.', button: 'Zurücksetzen' })) return false; await api('DELETE', '/day/layout'); state.home = false; toast('Wieder wie am Anfang.'); return true; },
    save: async () => { await api('PUT', '/day/layout', { tiles: list, own, home, phone: phone ? sequence(list, phone) : [] }); state.home = home; toast('Gespeichert.'); return true; },
  };
  page.addEventListener('change', (e) => { if (e.target.matches('[data-home]')) home = e.target.checked; });
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-do], [data-add], [data-quick], [data-build], [data-end]');
    if (!b) return;
    const x = b.dataset;
    try {
      if (x.do) await deeds[x.do](b.closest('[data-tile]').dataset.tile);
      else if (x.add) await add(x.add, ...(tiles[x.add].size || [6, 6]));
      else if (x.quick) await addOwn(presets()[Number(x.quick)]);
      else if ('build' in x) { const v = await build(); if (v) await addOwn(v); } else if (x.end) {
        b.disabled = true;
        try { if (await ends[x.end]()) { page.classList.remove('tk-arrange'); reload(); } } finally { b.disabled = false; }
      }
    } catch (error) { oops(error); }
  });
  grid.addEventListener('keydown', (e) => {
    const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key], key = e.target.matches('[data-grip]') && e.target.closest('[data-tile]').dataset.tile;
    if (!step || !key) return;
    e.preventDefault();
    e.stopPropagation();
    const t = list.find((v) => v.key === key);
    if (stacked()) around(key, step[1]);
    else if (e.shiftKey) list = change(list, key, { w: t.w + step[0], h: t.h + step[1] });
    else if (step[1] > 0) { const below = reading(list).find((v) => v.y >= t.y + t.h && v.x < t.x + t.w && t.x < v.x + v.w); if (below) list = change(list, key, { y: below.y + 1 }); } else list = change(list, key, { x: t.x + step[0], y: t.y + step[1] });
    apply();
  });

  // with mouse or finger: the tile snaps to the grid, the others make room at once
  grid.addEventListener('pointerdown', (down) => {
    const tile = down.target.closest('[data-tile]'), pull = !!down.target.closest('[data-size]');
    if (!tile || down.button || stacked() || (down.target.closest('button') && !down.target.closest('[data-grip]')) || (down.pointerType === 'touch' && !pull && !down.target.closest('[data-grip]'))) return;
    down.preventDefault();
    const key = tile.dataset.tile, base = list, held = base.find((t) => t.key === key), r = tile.getBoundingClientRect(), dx = down.clientX - r.left, dy = down.clientY - r.top, ex = r.right - down.clientX, ey = r.bottom - down.clientY;
    let x = down.clientX, y = down.clientY, moving = false, timer = 0;
    const follow = () => {
      const g = grid.getBoundingClientRect(), cell = (g.width + gap) / columns, line = row + gap;
      list = change(base, key, pull ? { w: (x + ex - g.left + gap) / cell - held.x, h: (y + ey - g.top + gap) / line - held.y } : { x: (x - dx - g.left) / cell, y: (y - dy - g.top) / line });
      apply();
    };
    const move = (e) => {
      x = e.clientX; y = e.clientY;
      if (!moving) {
        if (Math.hypot(x - down.clientX, y - down.clientY) < 5) return;
        moving = true;
        tile.classList.add('tk-held');
        document.body.classList.add('tk-dragging');
        timer = setInterval(() => { const by = y < 100 ? -14 : y > innerHeight - 50 ? 14 : 0; if (by) { scrollBy(0, by); follow(); } }, 16);
      }
      e.preventDefault();
      follow();
    };
    const end = (back) => {
      clearInterval(timer);
      removeEventListener('pointermove', move);
      removeEventListener('pointerup', up);
      removeEventListener('pointercancel', cancel);
      removeEventListener('keydown', key_, true);
      if (back) { list = base; apply(); }
      tile.classList.remove('tk-held');
      document.body.classList.remove('tk-dragging');
    };
    const up = () => end(false), cancel = () => end(true), key_ = (e) => { if (e.key === 'Escape') { e.stopPropagation(); cancel(); } };
    addEventListener('pointermove', move, { passive: false });
    addEventListener('pointerup', up);
    addEventListener('pointercancel', cancel);
    addEventListener('keydown', key_, true);
  });
}
