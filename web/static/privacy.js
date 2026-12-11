const preference = 'private-ledger.hide-amounts';
const mask = '•••••';

export function createPrivacy(storage, selectDisplays) {
  let hidden = false;
  try {
    hidden = storage.getItem(preference) === 'true';
  } catch {
    // The active preference still works when storage is disabled.
  }
  const values = new WeakMap();

  function paint(node) {
    node.textContent = hidden ? mask : values.get(node);
  }

  return {
    get hidden() {
      return hidden;
    },
    display(node, formattedValue) {
      values.set(node, formattedValue);
      node.setAttribute('data-money', '');
      paint(node);
      return node;
    },
    set(next) {
      hidden = next;
      try {
        storage.setItem(preference, String(hidden));
      } catch {
        // Keep the preference for this page.
      }
      for (const node of selectDisplays()) {
        if (values.has(node)) paint(node);
      }
    },
  };
}
