const integer = new Intl.NumberFormat('en-US');

// Keep the decimal digits reported by the vault, including trailing zeros.
export function grouped(value) {
  const raw = String(value);
  const unsigned = raw.startsWith('-') ? raw.slice(1) : raw;
  const [whole, fraction] = unsigned.split('.');
  return (raw.startsWith('-') ? '-' : '') + integer.format(BigInt(whole)) +
    (fraction === undefined ? '' : '.' + fraction);
}

export function currency(raw) {
  if (raw == null) return '—';
  return raw.startsWith('-') ? '-$' + grouped(raw.slice(1)) : '$' + grouped(raw);
}

export function vaultStatus(report) {
  const warnings = report.Warnings?.length ?? 0;
  if (!report.Healthy) return ['unhealthy', 'Vault unhealthy · ' + grouped(report.Errors?.length ?? 0) + ' errors'];
  if (warnings) return ['warning', 'Vault · ' + grouped(warnings) + (warnings === 1 ? ' warning' : ' warnings')];
  return ['healthy', 'Vault healthy'];
}

export function periodStatus(stubs, year) {
  const actual = new Set(stubs.filter(stub => stub.Status === 'actual').map(stub => stub.PayDate.slice(0, 7)));
  return period => {
    const month = year + '-' + String(period.Month).padStart(2, '0');
    return period.Status === 'actual' && !actual.has(month) ? 'Actual · no pay stub' : period.Status;
  };
}
