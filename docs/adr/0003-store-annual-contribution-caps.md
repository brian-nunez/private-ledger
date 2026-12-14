---
status: accepted
date: 2026-12-10
---

# Store annual contribution caps in the vault

## Context and Problem Statement

A contribution cap applies to a particular account and calendar year. Changes to the cap need an audit trail, and exports must retain the configured amount.

## Decision Outcome

Migration 0004 stores one cap per year, label, and account. A foreign key ties the cap to an existing account. The annual limit is a nonnegative integer in cents. Saving it and recording its previous and new values happen in one transaction.

The progress report sums signed transactions with the invested behavior for that account and year. A zero cap produces a zero percentage. Lossless exports include configured caps as exact decimal strings.

## Considered Options

- A preferences file would split the cap from the ledger transaction and from vault backups.
- Inferring a cap from account type would discard user-entered limits and make historical values depend on application defaults.
