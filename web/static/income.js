import { periodStatus } from './format.js';
import { api } from './api.js';
import { barChart } from './charts.js';
import { element, lines, money, panel, percent, table } from './ui.js';

export async function renderIncome(root, year = new Date().getFullYear(), showError = () => {}) {
  const [income, stubs, periods, projections] = await Promise.all([
    api('analytics/income?year=' + year), api('pay-stubs?year=' + year),
    api('income/periods?year=' + year), api('analytics/projections?year=' + year + '&month=1&years=10'),
  ]);
  const summaries = element('div', '', 'income-summaries');
  summaries.append(
    ...incomePanels(income, periods, year),
    paycheckPanel(stubs),
  );
  root.replaceChildren(yearPicker(root, year, showError), summaries, capPanel(income.OASDICapStatus), monthlyPanel(periods, stubs, year),
    panel('Projected Net Worth', barChart(projections.map(row => ({ label: String(row.EndYear), value: row.Total })))));
}

function incomePanels(income, periods, year) {
  const actual = periods.filter(row => row.Status === 'actual').length;
  const projected = periods.filter(row => row.Status === 'projected').length;
  const count = n => n + (n === 1 ? ' month' : ' months');
  const note = text => element('p', text, 'income-note');
  const recorded = panel('YTD Actual', note(year + ' · ' + count(actual) + ' marked actual'),
    actual ? incomeTotals(income.YTDActual) : element('p', 'No actual income recorded.', 'empty-state'));
  if (!projected) {
    const reason = actual === 12
      ? 'All 12 months are marked actual. No projections were added. Check Monthly Income for any missing pay stubs.'
      : 'No projected months. Apply an income baseline in Data to estimate the remaining months.';
    return [recorded, panel('Year outlook', note(reason))];
  }
  const title = actual + projected === 12 ? 'Est. Full Year' : 'Partial estimate';
  const estimate = panel(title, note(count(actual) + ' actual + ' + count(projected) + ' projected'),
    incomeTotals(income.EstFullYear));
  estimate.classList.add('forecast');
  return [recorded, estimate];
}

function yearPicker(root, year, showError) {
  const form = element('form', '', 'income-year');
  const label = element('label', 'Income year');
  const input = element('input');
  input.type = 'number';
  input.min = '1';
  input.max = '9999';
  input.value = String(year);
  label.append(input);
  const submit = element('button', 'View year', 'ledger-button');
  submit.type = 'submit';
  form.append(label, submit);
  form.addEventListener('submit', async event => {
    event.preventDefault();
    submit.disabled = true;
    try {
      await renderIncome(root, Number(input.value), showError);
    } catch (error) {
      showError(error);
      submit.disabled = false;
    }
  });
  return form;
}

function incomeTotals(totals) {
  return lines([
    ['Paychecks', money(totals.PaycheckGross)], ['Bonus', money(totals.BonusGross)],
    ['Passive', money(totals.PassiveGross)], ['Pre-Tax', money(totals.PreTax)],
    ['Federal', money(totals.FederalTax)], ['State', money(totals.StateTax)],
    ['Social Security (OASDI)', money(totals.SocialSecurity)], ['Medicare', money(totals.Medicare)],
    ['Total FICA', money(totals.TotalFICA)], ['Tax rate', percent(totals.EffectiveTaxRate)],
    ['Net', money(totals.Net)],
  ]);
}

function paycheckPanel(stubs) {
  const contents = element('div');
  const label = element('label', 'Paycheck');
  const picker = element('select');
  picker.setAttribute('aria-label', 'Paycheck');

  label.append(picker);
  if (!stubs.length) return panel('Selected Paycheck', element('p', 'No pay stubs for this year.', 'empty-state'));

  for (const [i, stub] of stubs.entries()) {
    const opt = element('option', stub.PayDate + ' · ' + stub.Source);
    opt.value = String(i);
    picker.append(opt);
  }
  function showSelection() {
    const stub = stubs[Number(picker.value)];
    contents.replaceChildren(lines([
      ['Gross', money(stub.Gross)], ['Pre-Tax', money(stub.PreTax)],
      ['Federal', money(stub.Fed)], ['State', money(stub.State)],
      ['Social Security (OASDI)', money(stub.SS)], ['Medicare', money(stub.Med)],
      ['Total FICA', money(stub.TotalFICA)], ['Net', money(stub.Net)],
    ]));
  }
  picker.addEventListener('change', showSelection);
  showSelection();
  return panel('Selected Paycheck', label, contents);
}

function capPanel(cap) {
  if (!cap.WageCap.cents) {
    return panel('Social Security Wage Cap',
      element('p', 'No wage cap configured for this year. Set it in Data under Income baseline.', 'empty-state'));
  }
  return panel('Social Security Wage Cap', lines([
    ['Wage cap', money(cap.WageCap)], ['YTD taxable wages', money(cap.YTDTaxableWages)],
    ['Remaining', money(cap.RemainingToCap)], ['Status', cap.CapReached ? 'Reached in month ' + cap.CapHitMonth : 'Not reached'],
  ]));
}

function monthlyPanel(periods, stubs, year) {
  const status = periodStatus(stubs, year);
  return panel('Monthly Income', table(['Month', 'Status', 'Pay', 'Bonus', 'Passive'],
    periods.map(period => [String(period.Month), status(period), money(period.Pay), money(period.Bonus), money(period.Passive)])));
}
