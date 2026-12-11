import { privacy } from './app.js';

export function element(tag, text = '', className = '') {
  const node = document.createElement(tag);
  node.textContent = text;
  if (className) node.className = className;
  return node;
}

export function money(value) {
  const node = element('span', '', 'amount');
  const raw = value?.decimal;
  const text = raw == null ? '—' : raw.startsWith('-') ? '-$' + raw.slice(1) : '$' + raw;
  return privacy.display(node, text);
}

export function percent(value) {
  return value?.decimal == null ? '—' : value.decimal + '%';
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
