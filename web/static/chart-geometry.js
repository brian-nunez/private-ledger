export function relativeWidths(values) {
  const maximum = values.reduce((max, value) => Math.max(max, Math.abs(value ?? 0)), 0);
  return values.map(value => maximum === 0 ? 0 : Math.min(100, Math.abs(value ?? 0) * 100 / maximum));
}

export function historyPoints(values) {
  if (!values.length) return [];
  const low = Math.min(...values);
  const high = Math.max(...values);
  return values.map((value, index) => ({
    x: values.length === 1 ? 300 : 600 * index / (values.length - 1),
    y: high === low ? 90 : 170 - 160 * (value - low) / (high - low),
  }));
}
