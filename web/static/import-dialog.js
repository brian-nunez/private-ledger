import { grouped } from './format.js';
import { createImportFlow, encodeBytes } from './import-flow.js';
import { element, lines, money, table } from './ui.js';

export function mountImportDialog(root, onCommitted) {
  const flow = createImportFlow();
  const form = element('form', '', 'editor-form');
  const source = fileField('Statement, pay stub, or account snapshot', '.json,.csv');
  const mapping = fileField('CSV mapping profile', '.json');
  const preview = element('button', 'Preview import', 'ledger-button');
  const confirm = element('button', 'Confirm Import', 'ledger-button primary-button');
  const output = element('div', '', 'import-preview');
  const status = element('p', '', 'editor-status');
  status.setAttribute('role', 'status');
  preview.type = 'submit';
  confirm.type = 'button';
  confirm.disabled = true;
  mapping.label.hidden = true;
  form.append(source.label, mapping.label, preview, confirm, status, output);
  root.replaceChildren(form);

  let revision = 0;
  function clearPreview() {
    revision += 1;
    flow.reset();
    confirm.disabled = true;
    output.replaceChildren();
    status.textContent = '';
    mapping.label.hidden = !source.input.files[0]?.name.toLowerCase().endsWith('.csv');
  }

  source.input.addEventListener('change', clearPreview);
  mapping.input.addEventListener('change', clearPreview);
  form.addEventListener('submit', async event => {
    event.preventDefault();
    confirm.disabled = true;
    preview.disabled = true;
    source.input.disabled = true;
    mapping.input.disabled = true;
    const current = ++revision;
    try {
      const input = await readImportFiles(source.input.files[0], mapping.input.files[0]);
      const diff = await flow.preview(input);
      if (current !== revision) return;
      output.replaceChildren(renderDiff(diff));
      status.textContent = diff.CanCommit ? 'Preview ready. Confirm to write to the vault.' : 'Resolve the blocking issues before importing.';
      confirm.disabled = !diff.CanCommit;
    } catch (error) {
      status.textContent = error.message;
    } finally {
      preview.disabled = false;
      source.input.disabled = false;
      mapping.input.disabled = false;
    }
  });

  confirm.addEventListener('click', async () => {
    confirm.disabled = true;
    preview.disabled = true;
    source.input.disabled = true;
    mapping.input.disabled = true;
    try {
      const result = await flow.commit();
      status.textContent = 'Committed batch ' + result.Batch.ID + ' · ' + grouped(result.RecordsApplied) + ' records applied';
      output.replaceChildren();
      onCommitted();
    } catch (error) {
      status.textContent = error.message;
      confirm.disabled = false;
    } finally {
      preview.disabled = false;
      source.input.disabled = false;
      mapping.input.disabled = false;
    }
  });
}

function fileField(labelText, accept) {
  const label = element('label', labelText);
  const input = element('input');
  input.type = 'file';
  input.accept = accept;
  label.append(input);
  return { label, input };
}

async function readImportFiles(file, profileFile) {
  if (!file) throw new Error('Choose an input file.');
  if (file.size > 11 * 1024 * 1024) throw new Error('The selected file exceeds the import request budget.');
  const csv = file.name.toLowerCase().endsWith('.csv');
  if (csv && !profileFile) throw new Error('Choose a CSV mapping profile.');
  if (csv && profileFile.size > 1024 * 1024) throw new Error('The CSV profile exceeds the request budget.');
  const payload = {
    filename: file.name,
    format: csv ? 'csv' : 'json_v1',
    contents_base64: encodeBytes(new Uint8Array(await file.arrayBuffer())),
  };
  if (csv) payload.profile = JSON.parse(await profileFile.text());
  return payload;
}

function renderDiff(diff) {
  const details = element('section');
  details.append(lines([
    ['New records', grouped(diff.ToAdd)],
    ['Duplicates', grouped(diff.Duplicates)],
    ['Conflicts', grouped(diff.Conflicts)],
  ]));
  const messages = element('ul', '', 'preview-messages');
  for (const issue of [...(diff.Report?.Errors ?? []), ...(diff.Report?.Warnings ?? [])]) {
    messages.append(element('li', [issue.Field, issue.Message].filter(Boolean).join(' · ')));
  }
  for (const conflict of diff.Report?.Conflicts ?? []) {
    messages.append(element('li', [conflict.Kind, conflict.EntityID, conflict.Message].filter(Boolean).join(' · ')));
  }
  details.append(messages, table(['Account', 'Action', 'Before', 'After', 'Change'],
    (diff.Accounts ?? []).map(account => [
      account.Name, account.IsNew ? 'Create' : 'Update',
      money(account.BeforeBalance), money(account.AfterBalance), money(account.Delta),
    ])));
  return details;
}
