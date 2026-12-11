export function relativeWidths(values) {
  const maximum = values.reduce((max, value) => Math.max(max, Math.abs(value ?? 0)), 0);
  return values.map(value => maximum === 0 ? 0 : Math.min(100, Math.abs(value ?? 0) * 100 / maximum));
}
