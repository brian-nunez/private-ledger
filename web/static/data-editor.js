import { describeCheck, issueLabel } from './verification.js';
import { grouped, periodStatus } from './format.js';
import { api, send } from './api.js';
import { privacy } from './app.js';
import { element, lines, money, pagedRows, panel, percent, table } from './ui.js';

const currentYear = () => new Date().getFullYear();

const tabs = [
  ['payroll', 'Income & Paychecks', payroll],
  ['rates', 'Account Rates', accountRates],
  ['transactions', 'Transactions & Taxonomy', transactions],
  ['accounts', 'Accounts Registry', accounts],
  ['vault', 'Vault Operations', vault],
];

export function mountDataEditor(root) {
  const selection = element('div', '', 'data-tabs');
  const body = element('div', '', 'data-panels');
  const feedback = element('p', '', 'editor-status');
  feedback.setAttribute('role', 'status');
  let revision = 0;
  let active = tabs[0];

  async function render(tab) {
    active = tab;
    const version = ++revision;
    for (const button of selection.children) button.setAttribute('aria-pressed', String(button.dataset.tab === tab[0]));
    try {
      const panels = await tab[2](() => render(active), feedback);
      if (version === revision) body.replaceChildren(...panels);
    } catch (error) {
      if (version === revision) feedback.textContent = error.message;
    }
  }

  for (const tab of tabs) {
    const button = element('button', tab[1], 'ledger-button');
    button.dataset.tab = tab[0];
    button.addEventListener('click', () => { feedback.textContent = ''; void render(tab); });
    selection.append(button);
  }
  root.replaceChildren(selection, feedback, body);
  void render(active);
  return () => render(active);
}

function savedMessage(result) {
  return result?.ID ? 'Saved · ' + result.ID : 'Saved';
}

function editorForm(fields, label, mutate, refresh, feedback, describe = savedMessage) {
  const form = element('form', '', 'editor-form');
  for (const spec of fields) form.append(formField(...spec));
  const submit = element('button', label, 'ledger-button primary-button');
  submit.type = 'submit';
  form.append(submit);
  form.addEventListener('submit', async event => {
    event.preventDefault();
    submit.disabled = true;
    feedback.textContent = '';
    try {
      const result = await mutate(Object.fromEntries(new FormData(form)));
      feedback.textContent = describe(result);
      await refresh();
      document.dispatchEvent(new Event('ledger:changed'));
    } catch (error) {
      feedback.textContent = error.message;
    } finally {
      submit.disabled = false;
    }
  });
  return form;
}

function formField(name, title, initial = '', options) {
  const label = element('label', title);
  const input = element(options ? 'select' : 'input');
  input.name = name;
  if (options) {
    for (const [value, text] of options) {
      const option = element('option', text);
      option.value = value;
      input.append(option);
    }
  }
  input.value = initial || input.value;
  label.append(input);
  return label;
}

function editField(resource, rows, fields, refresh, feedback) {
  if (!rows.length) return element('p', 'No records to edit.', 'empty-state');
  return editorForm([
    ['id', 'Record', '', rows.map(row => [row.ID, row.Name ?? row.DisplayDescription ?? row.PayDate])],
    ['field', 'Field', '', fields],
    ['value', 'New value'],
    ['reason', 'Reason'],
  ], 'Save field', async ({ id, ...payload }) => send(resource + '/' + encodeURIComponent(id), 'PATCH', payload), refresh, feedback);
}

function overrideControls(resource, records, refresh, feedback) {
  const pinned = records.flatMap(row => (row.OverriddenFields ?? []).map(field => [row, field]));
  if (!pinned.length) return element('p', 'No manual overrides.', 'empty-state');
  return table(['Record', 'Pinned field', 'Action'], pinned.map(([row, field]) => {
    const button = element('button', 'Reset Override', 'ledger-button');
    button.addEventListener('click', async () => {
      button.disabled = true;
      try {
        await send(resource + '/' + encodeURIComponent(row.ID) + '/overrides/' + encodeURIComponent(field), 'DELETE');
        feedback.textContent = 'Override cleared';
        await refresh();
      } catch (error) {
        feedback.textContent = error.message;
      } finally {
        button.disabled = false;
      }
    });
    return [row.Name ?? row.DisplayDescription ?? row.PayDate, field, button];
  }));
}

async function payroll(refresh, feedback) {
  const [stubs, periods] = await Promise.all([api('pay-stubs'), api('income/periods?year=' + currentYear())]);
  const status = periodStatus(stubs, currentYear());
  const forms = [
    panel('Paycheck amounts', payAmountEditor(stubs, refresh, feedback), overrideControls('pay-stubs', stubs, refresh, feedback)),
    panel('Income baseline', baselineEditor(refresh, feedback)),
    panel('Monthly income periods', table(['Month', 'Status', 'Pay', 'Bonus', 'Social Security'],
      periods.map(row => [String(row.Month), status(row), money(row.Pay), money(row.Bonus), money(row.SS)])),
      editorForm([
        ['year', 'Year', String(currentYear())], ['month', 'Month', '1'],
        ['field', 'Field', '', [['pay_cents', 'Pay'], ['bonus_cents', 'Bonus'], ['passive_cents', 'Passive']]],
        ['value', 'New amount (cents)'], ['reason', 'Reason'],
      ], 'Update period', values => send('income/periods', 'PATCH',
        { ...values, year: Number(values.year), month: Number(values.month) }), refresh, feedback)),
  ];
  return forms;
}

const paycheckFields = [
  ['gross', 'Gross', 'Gross'], ['pre_tax', 'Pre-tax', 'PreTax'], ['federal', 'Federal', 'Fed'],
  ['state', 'State', 'State'], ['social_security', 'Social Security', 'SS'],
  ['medicare', 'Medicare', 'Med'], ['net', 'Net', 'Net'],
];

function payAmountEditor(stubs, refresh, feedback) {
  if (!stubs.length) return element('p', 'Import a pay stub to edit its amounts.', 'empty-state');
  const form = editorForm([
    ['id', 'Paycheck', stubs[0].ID, stubs.map(stub => [stub.ID, stub.PayDate + ' · ' + stub.Source])],
    ...paycheckFields.map(([name, title, key]) => [name, title, stubs[0][key].decimal]), ['reason', 'Reason'],
  ], 'Save paycheck amounts', ({ id, ...amounts }) => send('pay-stubs/' + encodeURIComponent(id) + '/amounts', 'PATCH', amounts),
  refresh, feedback);
  for (const [name] of paycheckFields) {
    const input = form.elements.namedItem(name);
    input.type = privacy.hidden ? 'password' : 'text';
    input.dataset.moneyInput = '';
  }

  const picker = form.elements.namedItem('id');
  picker.addEventListener('change', () => {
    const selected = stubs.find(stub => stub.ID === picker.value);
    for (const [name, , key] of paycheckFields) form.elements.namedItem(name).value = selected[key].decimal;
  });
  return form;
}

function baselineEditor(refresh, feedback) {
  const wrapper = element('div');
  wrapper.append(editorForm([
    ['year', 'Year', String(currentYear())], ['salary', 'Base salary', '0.00'], ['bonus', 'Annual bonus', '0.00'],
    ['bonus_month', 'Bonus month', '12'], ['paychecks', 'Paychecks per year', '12'],
    ['federal', 'Federal rate', '0'], ['state', 'State rate', '0'],
    ['social_security', 'Social Security rate', '0'], ['wage_cap', 'Wage cap', '0.00'],
    ['medicare', 'Medicare rate', '0'], ['pre_tax', 'Annual pre-tax deductions', '0.00'], ['reason', 'Reason'],
  ], 'Save baseline', values => send('income/baselines/decimal', 'PUT',
    { ...values, year: Number(values.year), bonus_month: Number(values.bonus_month), paychecks: Number(values.paychecks) }),
  refresh, feedback));
  wrapper.append(editorForm([['year', 'Year', String(currentYear())], ['reason', 'Reason']],
    'Apply to projected months', values => send('income/baselines/apply', 'POST', { ...values, year: Number(values.year) }),
    refresh, feedback));
  return wrapper;
}

async function accountRates(refresh, feedback) {
  const records = await api('accounts');
  if (!records.length) return [panel('Account Rates', element('p', 'Create or import an account to set rate overrides.'))];
  return [panel('Account Rates', editorForm([
    ['id', 'Account', '', records.map(row => [row.ID, row.Name])],
    ['year', 'Year', String(currentYear())], ['month', 'Month', '1'],
    ['rate', 'Annualized rate (%)'], ['contribution', 'Monthly contribution', '0.00'],
    ['operation', 'Apply to', 'month', [['month', 'This month only'], ['forward', 'Fill forward through December']]],
    ['reason', 'Reason'],
  ], 'Save rate override', ({ id, operation, ...values }) => send('accounts/' + encodeURIComponent(id) + '/rates', 'PUT',
    { ...values, year: Number(values.year), month: Number(values.month), fill_forward: operation === 'forward' }),
  refresh, feedback))];
}

async function transactions(refresh, feedback) {
  const [txs, flows, buckets, groups, rules] = await Promise.all([
    api('transactions'), api('taxonomy/flow-types'), api('taxonomy/buckets'),
    api('taxonomy/merchant-groups'), api('rules'),
  ]);
  return [
    panel('Transactions', pagedRows(txs, rows => editField('transactions', rows, [
      ['display_description', 'Description'], ['flow_type_id', 'Flow type ID'],
      ['bucket_id', 'Bucket ID'], ['merchant_group_id', 'Merchant group ID'],
    ], refresh, feedback), 'Transaction editor pages'), overrideControls('transactions', txs, refresh, feedback)),
    taxonomyPanel(flows, buckets, groups, refresh, feedback),
    rulesPanel(rules, refresh, feedback),
  ];
}

function directory(name, rows, headers, render) {
  const box = element('div', '', 'directory');
  const search = element('input');
  search.type = 'search';
  search.placeholder = 'Search ' + name;
  search.setAttribute('aria-label', search.placeholder);
  const results = element('div');
  const count = element('span');
  const toolbar = element('div', '', 'directory-tools');
  toolbar.append(search, count);
  function update() {
    const query = search.value.trim().toLowerCase();
    const filtered = rows.filter(row => row.some(value => value.toLowerCase().includes(query)));
    count.textContent = grouped(filtered.length) + ' of ' + grouped(rows.length);
    results.replaceChildren(filtered.length
      ? pagedRows(filtered, page => table(headers, page.map(render)), name + ' pages', 15)
      : element('p', query ? 'No matches. Try another search.' : 'No entries yet.', 'empty-state'));
  }
  search.addEventListener('input', update);
  box.append(toolbar, results);
  update();
  return box;
}

function taxonomyPanel(flows, buckets, groups, refresh, feedback) {
  const entries = [['Flow type', flows], ['Bucket', buckets], ['Merchant group', groups]]
    .flatMap(([kind, items]) => items.map(item => [kind, item.ID, item.Name]));
  return panel('Taxonomy', directory('taxonomy', entries, ['Kind', 'ID', 'Name'], row => row),
  editorForm([
    ['kind', 'Kind', '', [['flow-types', 'Flow type'], ['buckets', 'Bucket'], ['merchant-groups', 'Merchant group']]],
    ['id', 'ID'], ['name', 'Name'], ['bucket', 'Parent bucket ID'],
    ['behavior', 'Flow behavior', 'spending', ['spending', 'income', 'invested', 'neutral'].map(value => [value, value])],
    ['reason', 'Reason'],
  ], 'Save taxonomy entry', values => {
    const value = { ID: values.id, Name: values.name };
    if (values.kind === 'merchant-groups') value.BucketID = values.bucket;
    if (values.kind === 'flow-types') value.Behavior = values.behavior;
    return send('taxonomy/' + values.kind, 'PUT', { value, reason: values.reason });
  }, refresh, feedback));
}

function rulesPanel(rules, refresh, feedback) {
  return panel('Categorization Rules', table(['ID', 'Priority', 'Pattern'], rules.map(rule => [rule.ID, grouped(rule.Priority), rule.Pattern])),
    editorForm([
      ['id', 'Rule ID'], ['priority', 'Priority', '100'], ['pattern', 'Pattern'],
      ['match', 'Match mode', '', [['contains', 'Contains'], ['exact', 'Exact'], ['prefix', 'Prefix']]],
      ['flow', 'Flow type ID'], ['bucket', 'Bucket ID'], ['merchant', 'Merchant group ID'],
    ], 'Save rule', values => send('rules', 'PUT', { value: {
      ID: values.id, Priority: Number(values.priority), Pattern: values.pattern, MatchMode: values.match,
      FlowTypeID: values.flow, BucketID: values.bucket, MerchantGroupID: values.merchant, Enabled: true,
    } }), refresh, feedback),
    editorForm([], 'Apply rules', () => send('rules/apply', 'POST'), refresh, feedback));
}

async function accounts(refresh, feedback) {
  const records = await api('accounts');
  return [panel('Accounts Registry', table(['Account', 'Group', 'Management', 'Balance', 'Rate'],
    records.map(account => [account.Name, account.AccountGroup, account.Management || 'Unspecified', money(account.CurrentBalance), percent(account.AnnualRate)])),
  editField('accounts', records, [
    ['name', 'Name'], ['institution', 'Institution'], ['mask_last4', 'Last four digits'],
    ['account_group', 'Account group'], ['tax_bucket', 'Tax bucket'], ['management', 'Management (managed, self_directed, or blank)'],
  ], refresh, feedback),
  editorForm([
    ['institution', 'Institution'], ['name', 'Account name'], ['mask', 'Last four digits'],
    ['group', 'Account group', 'cash', ['cash', 'brokerage', 'retirement'].map(value => [value, value])],
    ['tax', 'Tax bucket', 'taxable', ['taxable', 'tax_deferred', 'tax_free'].map(value => [value, value])],
    ['reason', 'Reason'],
  ], 'Create account', values => send('accounts', 'POST', {
    value: { Institution: values.institution, Name: values.name, MaskLast4: values.mask,
      AccountGroup: values.group, TaxBucket: values.tax, RateType: values.group === 'cash' ? 'apy' : 'return' },
    reason: values.reason,
  }), refresh, feedback))];
}

async function vault(refresh, feedback) {
  const batches = await api('batches');
  const checks = element('div', '', 'vault-actions');
  const exportLink = element('a', 'Download export', 'ledger-button');
  exportLink.href = '/api/v1/export?include_raw=true';
  exportLink.download = 'private-ledger.json';
  checks.append(exportLink);

  const outcome = element('div', '', 'verification');
  outcome.setAttribute('aria-live', 'polite');
  let revision = 0;
  for (const [path, title] of [['vault/integrity', 'Integrity Check'], ['vault/replay', 'Replay Verify']]) {
    const button = element('button', title, 'ledger-button');
    button.addEventListener('click', async () => {
      const request = ++revision;
      button.disabled = true;
      outcome.textContent = 'Running ' + title + '…';
      try {
        const result = await api(path);
        if (request === revision) showVerification(outcome, result);
      } catch (error) {
        if (request === revision) outcome.textContent = title + ' could not finish. ' + error.message;
      } finally {
        button.disabled = false;
      }
    });
    checks.append(button);
  }
  return [
    panel('Vault Operations', checks, outcome, editorForm([['destination', 'Backup file path']],
      'Create backup', values => send('vault/backup', 'POST', values), refresh, feedback,
      backup => 'Backup created · ' + backup.Path + '\nSHA-256: ' + backup.SHA256 +
        '\nSize: ' + grouped(backup.SizeBytes) + ' bytes · Schema: ' + backup.SchemaVersion)),
    panel('Import Batches', directory('batches', batches.map(batch => [batch.ID, batch.State, batch.SourceFormat]),
      ['Batch', 'State', 'Format', 'Action'], ([id, state, format]) => [
        id, state, format, state === 'committed' ? rollbackButton(id, refresh, feedback) : '—',
      ])),
  ];
}

function showVerification(outcome, result) {
  const { title, summary, groups } = describeCheck(result);
  outcome.replaceChildren(element('strong', title), element('p', summary.join(' · ')));
  for (const [name, rows] of groups) {
    if (!rows.length) continue;
    const details = element('details');
    details.append(element('summary', name + ' (' + grouped(rows.length) + ')'),
      pagedRows(rows, page => {
        const list = element('ul');
        for (const issue of page) list.append(element('li', issueLabel(issue)));
        return list;
      }, name + ' pages', 15));
    outcome.append(details);
  }
}

function rollbackButton(id, refresh, feedback) {
  const button = element('button', 'Rollback', 'ledger-button');
  button.addEventListener('click', async () => {
    if (!window.confirm('Roll back batch ' + id + '? Imported records from this batch will be reversed.')) return;
    button.disabled = true;
    const path = 'imports/' + encodeURIComponent(id) + '/rollback';
    try {
      try {
        await send(path, 'POST', { force: false });
      } catch (error) {
        if (error.status !== 409 || error.code !== 'manual_override_conflict') throw error;
        if (!window.confirm(error.message + '\nForce rollback and remove these manual overrides?')) return;
        await send(path, 'POST', { force: true });
      }
      feedback.textContent = 'Rolled back batch ' + id;
      await refresh();
      document.dispatchEvent(new Event('ledger:changed'));
    } catch (error) {
      feedback.textContent = error.message;
    } finally {
      button.disabled = false;
    }
  });
  return button;
}
