// Arranging the page of the day: tiles are moved by mouse, finger or button, put away and brought back.
import * as c from './core.js';
import { reload } from './tickets.js';
const { html, icon, api, state, toast, oops } = c;

/** The columns as they are to be shown. A tile the layout does not know yet stands where it belongs by default. */
export function arranged(layout, tiles) {
  const left = [], right = [], known = new Set([...(layout?.left || []), ...(layout?.right || []), ...(layout?.off || [])]);
  for (const [list, keys] of [[left, layout?.left], [right, layout?.right]]) for (const k of keys || []) if (tiles[k] && !left.includes(k) && !right.includes(k)) list.push(k);
  for (const [k, t] of Object.entries(tiles)) if (!t.extra && !known.has(k)) (t.right ? right : left).push(k);
  return { left, right };
}

const bar = (key, title) => html`<div class="tk-tilebar"><button type="button" class="pk-iconbtn tk-grip" data-grip aria-label="${title} ziehen" data-pk-tip="Ziehen">${icon('menu')}</button><b>${title}</b>
  <span class="pk-actions"><button type="button" class="pk-iconbtn" data-tile-do="up" aria-label="${title} nach oben">${icon('chevron-up')}</button><button type="button" class="pk-iconbtn" data-tile-do="down" aria-label="${title} nach unten">${icon('chevron-down')}</button><button type="button" class="pk-iconbtn tk-across" data-tile-do="across" aria-label="${title} in die andere Spalte" data-pk-tip="Andere Spalte">${icon('sync')}</button><button type="button" class="pk-iconbtn pk-iconbtn--red" data-tile-do="off" aria-label="${title} ausblenden" data-pk-tip="Ausblenden">${icon('x')}</button></span></div>`;

/** Turns the page into one that can be arranged. draw(key) resolves to what is in a tile. */
export function arrange(page, { layout, tiles, draw }) {
  const [left, right] = page.querySelectorAll('[data-column]'), all = () => [...page.querySelectorAll('[data-tile]')];
  const keysIn = (column) => [...column.querySelectorAll('[data-tile]')].map((x) => x.dataset.tile);
  page.classList.add('tk-arrange'); // pages that are being arranged do not refresh themselves
  const dress = (tile) => {
    const { title } = tiles[tile.dataset.tile], inside = document.createElement('div');
    inside.className = 'tk-tilebody';
    inside.inert = true;
    inside.append(...tile.childNodes);
    if (!inside.textContent.trim()) inside.innerHTML = html`<p class="pk-muted">Gerade leer</p>`;
    tile.hidden = false;
    tile.insertAdjacentHTML('afterbegin', bar(tile.dataset.tile, title));
    tile.append(inside);
  };
  all().forEach(dress);

  const head = page.querySelector('.pk-pagehead');
  head.querySelector('p').textContent = 'Zieh die Kacheln dorthin, wo du sie haben möchtest';
  head.querySelector('.pk-actions').innerHTML = html`${layout ? html`<button type="button" class="pk-btn pk-btn--plain" data-end="reset">${icon('refresh')} Wie am Anfang</button>` : ''}<button type="button" class="pk-btn pk-btn--plain" data-end="cancel">Abbrechen</button><button type="button" class="pk-btn" data-end="save">${icon('check')} Fertig</button>`;
  const tray = document.createElement('section');
  tray.className = 'pk-panel tk-tray';
  head.after(tray);
  let home = !!layout?.home;
  const drawTray = () => {
    const here = all().map((x) => x.dataset.tile), rest = Object.entries(tiles).filter(([k]) => !here.includes(k)), chips = (list) => list.map(([k, t]) => html`<button type="button" class="pk-btn pk-btn--plain pk-btn--small" data-add="${k}">${icon('plus')} ${t.title}</button>`);
    const views = rest.filter(([k]) => k.startsWith('view:')), others = rest.filter(([k]) => !k.startsWith('view:'));
    tray.innerHTML = html`<h2 class="pk-panel__title">Weitere Kacheln</h2><div class="pk-actions">${others.length ? chips(others) : html`<span class="pk-muted">Alle Kacheln sind auf der Seite.</span>`}</div>
      <div><span class="pk-label">Deine Ansichten</span>${views.length ? html`<div class="pk-actions">${chips(views)}</div>` : html`<p class="pk-help">${Object.keys(tiles).some((k) => k.startsWith('view:')) ? 'Alle Ansichten sind auf der Seite.' : 'Jeder Filter der Ticketliste kann eine Kachel sein: Stell ihn unter „Tickets“ ein und speichere ihn als Ansicht.'}</p>`}</div>
      <label class="pk-check"><input type="checkbox" data-home${home ? html` checked` : ''}><span>Nach dem Anmelden hier beginnen</span></label>`;
  };
  drawTray();

  const place = (tile, column, before) => { if (before ? tile.nextElementSibling !== before : column.lastElementChild !== tile) column.insertBefore(tile, before || null); };
  const actions = {
    up: (t) => t.previousElementSibling && t.parentElement.insertBefore(t, t.previousElementSibling),
    down: (t) => t.nextElementSibling && t.parentElement.insertBefore(t.nextElementSibling, t),
    across: (t) => (t.parentElement === left ? right : left).append(t),
    off: (t) => { t.remove(); drawTray(); },
  };
  const save = (body) => api('PUT', '/day/layout', body);
  const ends = {
    cancel: async () => {},
    reset: async () => { if (!await window.pk95ui.confirm({ title: 'Wie am Anfang?', text: 'Deine Anordnung geht verloren, alle Kacheln stehen wieder wie üblich.', button: 'Zurücksetzen' })) return false; await api('DELETE', '/day/layout'); state.home = false; toast('Wieder wie am Anfang.'); return true; },
    save: async () => { const l = keysIn(left), r = keysIn(right); await save({ left: l, right: r, off: Object.entries(tiles).filter(([k, t]) => !t.extra && !l.includes(k) && !r.includes(k)).map(([k]) => k), home }); state.home = home; toast('Gespeichert.'); },
  };
  page.addEventListener('change', (e) => { if (e.target.matches('[data-home]')) home = e.target.checked; });
  page.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-tile-do], [data-add], [data-end]');
    if (!b) return;
    const x = b.dataset;
    if (x.tileDo) {
      const tile = b.closest('[data-tile]');
      actions[x.tileDo](tile);
      if (tile.isConnected) { b.focus(); tile.scrollIntoView({ block: 'nearest' }); }
    } else if (x.add) {
      const tile = document.createElement('div');
      tile.className = 'tk-tile';
      tile.dataset.tile = x.add;
      (tiles[x.add].right ? right : left).append(tile);
      drawTray();
      try { tile.innerHTML = await draw(x.add); } catch (error) { oops(error); }
      dress(tile);
      tile.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
    } else {
      b.disabled = true;
      try { if (await ends[x.end]() !== false) { page.classList.remove('tk-arrange'); reload(); } } catch (error) { oops(error); } finally { b.disabled = false; }
    }
  });

  // moved with mouse or finger: the tile goes where it is held, the others make room
  page.addEventListener('pointerdown', (down) => {
    const grip = down.target.closest('.tk-tilebar'), tile = grip?.closest('[data-tile]');
    if (!tile || down.button || (down.target.closest('button') && !down.target.closest('[data-grip]')) || (down.pointerType === 'touch' && !down.target.closest('[data-grip]'))) return;
    down.preventDefault();
    let x = down.clientX, y = down.clientY, moving = false, timer = 0;
    const settle = () => {
      const columns = [left, right], over = columns.find((k) => { const r = k.getBoundingClientRect(); return x >= r.left && x <= r.right && (columns.every((o) => o.getBoundingClientRect().left === r.left) ? y <= r.bottom || k === right : true); }) || tile.parentElement;
      const next = [...over.children].filter((k) => k !== tile).find((k) => { const r = k.getBoundingClientRect(); return y < r.top + r.height / 2; });
      place(tile, over, next);
    };
    const move = (e) => {
      x = e.clientX; y = e.clientY;
      if (!moving) {
        if (Math.hypot(x - down.clientX, y - down.clientY) < 5) return;
        moving = true;
        tile.classList.add('tk-held');
        document.body.classList.add('tk-dragging');
        timer = setInterval(() => { const by = y < 110 ? -14 : y > innerHeight - 60 ? 14 : 0; if (by) { scrollBy(0, by); settle(); } }, 16);
      }
      e.preventDefault();
      settle();
    };
    const from = [tile.parentElement, tile.nextElementSibling];
    const end = (back) => {
      clearInterval(timer);
      removeEventListener('pointermove', move);
      removeEventListener('pointerup', up);
      removeEventListener('pointercancel', cancel);
      removeEventListener('keydown', key, true);
      if (back && moving) from[0].insertBefore(tile, from[1]);
      tile.classList.remove('tk-held');
      document.body.classList.remove('tk-dragging');
    };
    const up = () => end(false), cancel = () => end(true), key = (e) => { if (e.key === 'Escape') { e.stopPropagation(); cancel(); } };
    addEventListener('pointermove', move, { passive: false });
    addEventListener('pointerup', up);
    addEventListener('pointercancel', cancel);
    addEventListener('keydown', key, true);
  });
}
