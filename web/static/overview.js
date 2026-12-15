import { api } from './api.js';
import { assetMix, barChart, historyChart } from './charts.js';
import { element, lines, money, pagedRows, panel, percent, table } from './ui.js';

const groupLabels = { cash: 'Cash', brokerage: 'Brokerage', retirement: 'Retirement & HSA' };
const taxLabels = { taxable: 'Taxable', tax_deferred: 'Tax Deferred', tax_free: 'Tax Free' };
const windows = [['6M', 6], ['1Y', 12], ['2Y', 24], ['All', 0]];

const monthLabel = row => String(row.Year) + '-' + String(row.Month).padStart(2, '0');

export async function renderOverview(root, showError) {
  const [overview, flow, accounts, types, buckets] = await Promise.all([
    api('analytics/overview?months=6'), api('analytics/cashflow?months=6'), api('accounts'),
    api('taxonomy/flow-types'), api('taxonomy/buckets'),
  ]);
  const accountNames = new Map(accounts.map(account => [account.ID, account.Name]));
  const flowNames = new Map(types.map(type => [type.ID, type.Name]));
  const bucketNames = new Map(buckets.map(bucket => [bucket.ID, bucket.Name]));
  const accountLabels = new Map(accounts.map(a => [a.ID,
    [a.Institution, a.Name, a.MaskLast4 && '••••' + a.MaskLast4].filter(Boolean).join(' · ')]));
  const activity = element('div', '', 'account-activity');
  let activeRequest = 0;

  async function filterActivity(params = {}) {
    const request = ++activeRequest;
    try {
      const transactions = await api('transactions?' + new URLSearchParams(params));
      if (request !== activeRequest) return;
      const content = pagedRows(transactions, rows => table(
        ['Posted', 'Description / Account', 'Bucket / Flow', 'Amount / Balance'],
        rows.map(tx => [
          pair(tx.PostedDate, tx.OverriddenFields?.length ? 'Manual override' : 'Imported'),
          pair(tx.DisplayDescription, accountLabels.get(tx.AccountID) ?? 'Unknown account'),
          pair(bucketNames.get(tx.BucketID) ?? 'Uncategorized', flowNames.get(tx.FlowTypeID) ?? '—'),
          pair(money(tx.Amount), money(tx.RunningBalance)),
        ]),
      ), 'Activity pages');
      activity.replaceChildren(content);
      if (params.account || params.bucket) {
        const reset = element('button', 'Show all transactions', 'text-button');
        reset.addEventListener('click', () => filterActivity());
        activity.prepend(reset);
      }
    } catch (error) {
      if (request === activeRequest) showError(error);
    }
  }

  const cashFlow = cashFlowPanel(flow.Months);
  if (!flow.ContributionCapProgress.length) cashFlow.classList.add('full-panel');
  const overviewBody = [
    hero(overview),
    historyPanel(overview.NetWorthHistory, showError),
    panel('Asset Mix', assetMix(overview.AssetMix, groupLabels)),
    panel('Tax Buckets', lines(overview.TaxBuckets.map(item => [taxLabels[item.Category] || item.Category, money(item.Balance)]))),
    returnsPanel(overview.ContributionsVsGrowth, accounts),
    growthPanel(overview.ContributionsVsGrowth, accountNames),
    cashPanel(overview.Cash),
    ...(flow.ContributionCapProgress.length ? [capsPanel(flow.ContributionCapProgress)] : []),
    cashFlow,
    spendingPanel(flow.Months.at(-1), bucketNames, filterActivity),
    accountPanel(accounts, filterActivity),
    panel('Account Activity', activity),
  ];
  root.replaceChildren(...overviewBody);
  await filterActivity();
}

function pair(primary, secondary) {
  const box = element('div', '', 'activity-cell');
  const detail = element('small');
  detail.append(secondary);
  box.append(primary, detail);
  return box;
}

function hero(overview) {
  const strip = element('div', '', 'kpi-strip');
  for (const [key, label] of Object.entries(groupLabels)) {
    const cell = element('div', '', 'kpi');
    cell.append(element('span', label), money(overview.AssetMix.find(item => item.Category === key)?.Balance));
    strip.append(cell);
  }
  const worth = panel('Net Worth', money(overview.Total), strip);
  worth.classList.add('worth-hero');
  return worth;
}

function historyPanel(initial, showError) {
  const controls = element('div', '', 'range-controls');
  const chart = element('div');
  const render = values => chart.replaceChildren(historyChart(values.map(point => ({ label: monthLabel(point), value: point.Total }))));
  render(initial);
  let request = 0;

  for (const [label, value] of windows) {
    const button = element('button', label, 'ledger-button');
    button.type = 'button';
    button.setAttribute('aria-pressed', String(value === 6));
    button.addEventListener('click', async () => {
      const id = ++request;
      try {
        const overview = await api('analytics/overview?months=' + value);
        if (id !== request) return;
        for (const current of controls.children) current.setAttribute('aria-pressed', String(current === button));
        render(overview.NetWorthHistory);
      } catch (error) {
        if (id === request) showError(error);
      }
    });
    controls.append(button);
  }
  return panel('Net Worth History', controls, chart);
}

function returnsPanel(returns, accounts) {
  const accountByID = new Map(accounts.map(account => [account.ID, account]));
  const labels = { managed: 'Managed', self_directed: 'Self-directed', '': 'Unspecified' };
  return panel('Managed vs. Self-Directed Returns', table(['Account', 'Management', 'Return'],
    returns.map(item => {
      const account = accountByID.get(item.AccountID);
      return [account?.Name ?? item.AccountID, labels[account?.Management ?? ''], percent(item.Return)];
    })));
}

function growthPanel(returns, names) {
  const series = returns.flatMap(item => {
    const name = names.get(item.AccountID) ?? item.AccountID;
    return [
      { label: name + ' · Contributions', value: item.NetContributions },
      { label: name + ' · Market growth', value: item.MarketChange },
    ];
  });
  const chart = barChart(series);
  chart.classList.add('growth-chart');
  return panel('Contributions & Market Growth', chart);
}

function cashPanel(cash) {
  return panel('Cash & Yield', lines([
    ['Cash balance', money(cash.Balance)],
    ['Weighted APY', percent(cash.WeightedAPY)],
    ['Estimated monthly interest', money(cash.MonthlyInterest)],
    ['Runway', cash.RunwayTenths ? (cash.RunwayTenths / 10).toFixed(1) + ' months' : '—'],
  ]));
}

function capsPanel(caps) {
  return panel('Annual Contribution Caps', table(['Account cap', 'Year', 'Contributed', 'Limit', 'Remaining', 'Used'],
    caps.map(cap => [cap.Label, String(cap.Year), money(cap.YTD), money(cap.AnnualCap), money(cap.Remaining), percent(cap.PctUsed)])));
}

function cashFlowPanel(months) {
  return panel('Monthly Cash Flow & Savings Rate',
    barChart(months.map(month => ({ label: monthLabel(month), value: month.NetSavings }))),
    table(['Month', 'Income', 'Spending', 'Net savings', 'Savings rate'], months.map(month => [
      monthLabel(month), money(month.Income), money(month.Spending), money(month.NetSavings), percent(month.SavingsRate),
    ])));
}

function spendingPanel(month, buckets, filter) {
  return panel('Spending Trends', table(['Bucket', 'Spending', 'Share', 'Change'],
    (month?.SpendingTrends ?? []).map(row => {
      const button = element('button', buckets.get(row.BucketID) ?? 'Uncategorized', 'text-button');
      button.addEventListener('click', () => filter({ bucket: row.BucketID }));
      return [button, money(row.Amount), percent(row.Share), percent(row.Drift)];
    })));
}

function accountPanel(accounts, filter) {
  const cards = element('div', '', 'account-cards');
  for (const account of accounts) {
    const card = element('button', '', 'account-card');
    card.type = 'button';
    card.append(element('strong', account.Name), element('span',
      account.Institution + (account.MaskLast4 ? ' · ••••' + account.MaskLast4 : '')));
    card.append(money(account.CurrentBalance), element('span', percent(account.AnnualRate)));
    card.addEventListener('click', () => filter({ account: account.ID }));
    cards.append(card);
  }
  if (!accounts.length) cards.append(element('p', 'No accounts yet. Use Import to add your first statement.', 'empty-state'));
  return panel('Accounts', cards);
}
