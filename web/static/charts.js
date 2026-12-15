import { element, money, percent } from './ui.js';
import { historyPoints, relativeWidths } from './chart-geometry.js';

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
    const tooltip = chartTooltip(Math.round(widths[i]) + '% of chart scale', row.value);
    mark.tabIndex = 0;
    mark.append(element('span', row.label), rail, money(row.value), tooltip);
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
    label.append(element('strong', percent(item.Share)), chartTooltip(percent(item.Share), item.Balance));
    label.tabIndex = 0;
    label.classList.add('mix-mark');
    legend.append(label);
  }

  const ring = element('div', '', 'donut');
  stops.push('#ede9df ' + position + '% 100%');
  ring.style.background = 'conic-gradient(' + stops.join(', ') + ')';
  ring.setAttribute('aria-hidden', 'true');
  group.append(ring, legend);
  return group;
}

function chartTooltip(relative, value) {
  const tooltip = element('span', '', 'chart-tooltip');
  tooltip.setAttribute('aria-hidden', 'true');
  tooltip.append(element('span', relative), money(value));
  return tooltip;
}

function svgNode(tag, attributes) {
  const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
  return node;
}

export function historyChart(series) {
  if (!series.length) return element('p', 'No history yet.', 'empty-state');
  const chart = element('div', '', 'history');
  const readout = element('div', '', 'history-readout');
  const plot = element('div', '', 'history-plot');
  const points = historyPoints(series.map(row => row.value.cents));
  const line = svgNode('svg', { viewBox: '0 0 600 180', preserveAspectRatio: 'none', 'aria-hidden': 'true' });
  line.append(svgNode('polyline', {
    points: points.map(p => p.x + ',' + p.y).join(' '),
    fill: 'none', stroke: 'currentColor', 'stroke-width': 2.5, 'vector-effect': 'non-scaling-stroke',
  }));
  const marker = element('span', '', 'history-marker');
  const slider = element('input');
  slider.type = 'range';
  slider.min = '0';
  slider.max = String(series.length - 1);
  slider.setAttribute('aria-label', 'Net worth month');
  slider.setAttribute('aria-describedby', 'history-value');
  readout.id = 'history-value';
  function select(index) {
    const row = series[index];
    slider.value = String(index);
    slider.setAttribute('aria-valuetext', row.label);
    readout.replaceChildren(element('span', row.label), money(row.value));
    marker.style.left = points[index].x / 6 + '%';
    marker.style.top = points[index].y / 1.8 + '%';
  }
  select(series.length - 1);
  plot.append(line, marker);
  chart.append(readout, plot);
  if (series.length > 1) {
    const axis = element('div', '', 'history-axis');
    axis.append(element('span', series[0].label), element('span', series.at(-1).label));
    slider.addEventListener('input', () => select(slider.valueAsNumber));
    plot.addEventListener('pointermove', event => {
      if (event.pointerType !== 'mouse' || event.buttons) return;
      const box = plot.getBoundingClientRect();
      const fraction = Math.max(0, Math.min(1, (event.clientX - box.left) / box.width));
      select(Math.round(fraction * (series.length - 1)));
    });
    plot.append(slider);
    const limits = element('div', '', 'history-limits');
    const low = series.reduce((a, b) => a.value.cents <= b.value.cents ? a : b);
    const high = series.reduce((a, b) => a.value.cents >= b.value.cents ? a : b);
    limits.append('Low ', money(low.value), ' · High ', money(high.value));
    chart.append(axis, limits);
  }
  return chart;
}
