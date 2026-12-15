import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { fileURLToPath } from 'node:url';
import { expect, test as base } from '@playwright/test';

const root = fileURLToPath(new URL('../../', import.meta.url));
export const fixture = name => root + 'internal/ingest/adaptors/jsonv1/testdata/v1/' + name + '.json';

export const test = base.extend({
  vault: async ({ page, browser }, use) => {
    const project = 'ledger-browser-' + randomUUID();
    let port = '0';
    const compose = (...args) => execFileSync('docker', [
      'compose', '-f', 'docker-compose.yml', '-p', project, ...args,
    ], { cwd: root, env: { ...process.env, LEDGER_PORT: port }, encoding: 'utf8' }).trim();
    const start = flag => compose('up', '--detach', '--wait', '--wait-timeout', '60', flag);
    const errors = [];
    const expected = new Map();
    let fresh;
    function monitor(target) {
      target.on('pageerror', error => errors.push(error.message));
      target.on('console', message => {
        if (message.type() !== 'error') return;
        const path = message.location().url;
        if (expected.has(path) && message.text().includes(String(expected.get(path)))) return;
        errors.push(message.text());
      });
    }
    monitor(page);
    try {
      start('--build');
      const container = compose('ps', '-q', 'ledger');
      expect(container).toMatch(/^[a-f0-9]{12,64}$/);
      const address = execFileSync('docker', ['port', container, '8420/tcp'], { encoding: 'utf8' }).trim();
      expect(address).toMatch(/^127\.0\.0\.1:[1-9]\d*$/);
      port = address.split(':')[1];
      const url = 'http://' + address;
      await page.goto(url);
      await expect(page.locator('#vault-health')).toHaveText('Vault healthy');
      await use({
        url,
        expectError: (path, code) => expected.set(url + '/api/v1/' + path, code),
        recreate: async ({ newSession = false } = {}) => {
          await page.goto('about:blank');
          start('--force-recreate');
          if (newSession) {
            fresh = await browser.newPage();
            monitor(fresh);
          }
          const target = fresh ?? page;
          await target.goto(url);
          await expect(target.locator('#vault-health')).toHaveText('Vault healthy');
          return target;
        },
        backupHash: () => compose('exec', '-T', 'ledger', 'sha256sum', '/data/test.db').split(' ')[0],
      });
      expect(errors).toEqual([]);
    } finally {
      try {
        await fresh?.close();
      } finally {
        compose('down', '--volumes', '--rmi', 'local');
      }
      expect(compose('ps', '-aq')).toBe('');
    }
  },
});

test.use({ actionTimeout: 10000 });

export async function preview(page, input, mapping) {
  await page.locator('#import-trigger').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Statement, pay stub, or account snapshot').setInputFiles(input);
  if (mapping) await dialog.getByLabel('CSV mapping profile').setInputFiles(mapping);
  await dialog.getByText('Preview import', { exact: true }).click();
  return dialog;
}

export async function commit(page, input, mapping) {
  const dialog = await preview(page, input, mapping);
  await expect(dialog.getByRole('status')).toContainText('Preview ready');
  await dialog.getByText('Confirm Import', { exact: true }).click();
  const status = dialog.getByRole('status');
  await expect(status).toContainText('Committed batch');
  const id = (await status.innerText()).split(' ')[2];
  await page.keyboard.press('Escape');
  return id;
}
