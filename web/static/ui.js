import { currency, grouped } from './format.js';
import { privacy } from './app.js';

export function element(tag, text = '', className = '') {
  const node = document.createElement(tag);
  node.textContent = text;
  if (className) node.className = className;
  return node;
}

export function money(value) {
  const node = element('span', '', 'amount');
  return privacy.display(node, currency(value?.decimal));
}

export function percent(value) {
  return value?.decimal == null ? '—' : grouped(value.decimal) + '%';
}

export function panel(title, ...children) {
  const box = element('article', '', 'dashboard-panel');
  box.append(element('h2', title), ...children);
  return box;
}

export function lines(rows) {
  const list = element('dl', '', 'metric-list');
  for (const [name, value] of rows) {
    list.append(element('dt', name));
    const description = element('dd');
    description.append(value instanceof Node ? value : document.createTextNode(value));
    list.append(description);
  }
  return list;
}

export function table(headers, rows) {
  if (!rows.length) return element('p', 'No entries for this selection.', 'empty-state');
  const outer = element('div', '', 'table-scroll');
  const result = element('table', '', 'ledger-table');
  const head = result.createTHead().insertRow();
  for (const label of headers) {
    const cell = element('th', label);
    cell.scope = 'col';
    head.append(cell);
  }
  const body = result.createTBody();
  for (const row of rows) {
    const tr = body.insertRow();
    for (const value of row) {
      const cell = tr.insertCell();
      cell.append(value instanceof Node ? value : document.createTextNode(value ?? '—'));
    }
  }
  outer.append(result);
  return outer;
}

export function pagedRows(rows, render, label) {
  const size = 50;
  if (rows.length <= size) return render(rows);
  const box = element('div');
  const controls = element('nav', '', 'page-controls');
  controls.setAttribute('aria-label', label);
  const range = element('span');
  range.setAttribute('role', 'status');
  const content = element('div');
  const last = Math.floor((rows.length - 1) / size);
  let page = 0;
  function action(name, target) {
    const button = element('button', name, 'ledger-button');
    button.type = 'button';
    button.addEventListener('click', () => display(target()));
    return button;
  }
  const first = action('First', () => 0);
  const previous = action('Previous', () => page - 1);
  const next = action('Next', () => page + 1);
  const end = action('Last', () => last);
  function display(index) {
    page = index;
    const start = index * size;
    const slice = rows.slice(start, start + size);
    range.textContent = grouped(start + 1) + '–' + grouped(start + slice.length) + ' of ' + grouped(rows.length);
    first.disabled = previous.disabled = index === 0;
    next.disabled = end.disabled = index === last;
    content.replaceChildren(render(slice));
  }
  controls.append(range, first, previous, next, end);
  box.append(controls, content);
  display(0);
  return box;
}
