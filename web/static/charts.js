import { element, money, percent } from './ui.js';
import { relativeWidths } from './chart-geometry.js';

export function barChart(series) {
  if (!series.length) return element('p', 'No history yet.', 'empty-state');
  const chart = element('ul', '', 'bar-chart');
  const widths = relativeWidths(series.map(row => row.value?.cents));

  for (const [i, row] of series.entries()) {
    const mark = element('li', '', 'bar-row');
    const rail = element('span', '', 'bar-rail');
    const fill = element('span', '', 'bar-fill');
    fill.style.inlineSize = widths[i] + '%';
    rail.setAttribute('aria-hidden', 'true');
    rail.append(fill);
    mark.title = row.label + ' · ' + Math.round(widths[i]) + '% of chart scale';
    mark.append(element('span', row.label), rail, money(row.value));
    chart.append(mark);
  }
  return chart;
}

export function assetMix(items, labels) {
  if (!items.length) return element('p', 'No active accounts to chart.', 'empty-state');
  const colors = ['#133c35', '#c29d47', '#8da397'];
  const group = element('div', '', 'asset-mix');
  const legend = element('ul', '', 'mix-legend');
  let position = 0;
  const stops = [];

  for (const [i, item] of items.entries()) {
    const share = Math.min(100 - position, Math.max(0, (item.Share?.micro_pct ?? 0) / 10000));
    const color = colors[i % colors.length];
    stops.push(color + ' ' + position + '% ' + (position + share) + '%');
    position += share;
    const label = element('li');
    label.append(element('span', labels[item.Category] ?? item.Category), money(item.Balance));
    label.append(element('strong', percent(item.Share)));
    legend.append(label);
  }

  const ring = element('div', '', 'donut');
  stops.push('#ede9df ' + position + '% 100%');
  ring.style.background = 'conic-gradient(' + stops.join(', ') + ')';
  ring.setAttribute('aria-hidden', 'true');
  group.append(ring, legend);
  return group;
}
