import { api } from './api.js';
import { createPrivacy } from './privacy.js';
import { renderOverview } from './overview.js';
import { renderIncome } from './income.js';
import { mountImportDialog } from './import-dialog.js';
import { mountDataEditor } from './data-editor.js';

export const privacy = createPrivacy(globalThis.localStorage, () => document.querySelectorAll('[data-money]'));
const privacyButton = document.querySelector('#privacy');
const errorBox = document.querySelector('#connection-error');
const healthBadge = document.querySelector('#vault-health');
const sections = ['overview', 'income', 'data'];
let refreshData;

export function showError(error) {
  errorBox.textContent = 'Vault connection: ' + error.message;
  errorBox.hidden = false;
}

export async function refreshHealth() {
  try {
    const health = await api('vault/integrity');
    healthBadge.dataset.state = health.Healthy ? 'healthy' : 'unhealthy';
    healthBadge.textContent = health.Healthy
      ? 'Vault healthy'
      : 'Vault unhealthy · ' + (health.Errors?.length ?? 0) + ' errors';
    errorBox.hidden = true;
  } catch (error) {
    healthBadge.dataset.state = 'unhealthy';
    healthBadge.textContent = 'Vault unavailable';
    showError(error);
  }
}

function updatePrivacyButton() {
  privacyButton.textContent = privacy.hidden ? 'Show Amounts' : 'Hide Amounts';
  privacyButton.setAttribute('aria-pressed', String(privacy.hidden));
}

function navigate() {
  const requested = location.hash.slice(1);
  const active = sections.includes(requested) ? requested : 'overview';
  for (const section of sections) {
    document.getElementById(section).hidden = section !== active;
  }
  for (const link of document.querySelectorAll('[data-view]')) {
    if (link.dataset.view === active) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  document.dispatchEvent(new CustomEvent('ledger:navigate', { detail: active }));
  if (active === 'data') {
    refreshData ??= mountDataEditor(document.getElementById('data-content'));
    return;
  }

  const content = document.getElementById(active + '-content');
  const loading = active === 'overview'
    ? renderOverview(content, showError)
    : renderIncome(content, new Date().getFullYear(), showError);

  void loading.catch(showError);
}

privacyButton.addEventListener('click', () => {
  privacy.set(!privacy.hidden);
  updatePrivacyButton();
  for (const input of document.querySelectorAll('[data-money-input]')) input.type = privacy.hidden ? 'password' : 'text';
  document.dispatchEvent(new Event('ledger:privacy'));
});
mountImportDialog(document.querySelector('#import-content'), () => {
  if (!document.getElementById('data').hidden && refreshData) void refreshData();
  else navigate();
  void refreshHealth();
});
document.addEventListener('ledger:changed', () => { void refreshHealth(); });
document.querySelector('#import-trigger').addEventListener('click', () => {
  document.querySelector('#import-dialog').showModal();
});
window.addEventListener('hashchange', navigate);
updatePrivacyButton();
navigate();
void refreshHealth();
