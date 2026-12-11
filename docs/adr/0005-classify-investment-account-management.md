---
status: accepted
date: 2026-12-10
---

# Store investment account management classifications

## Context and Problem Statement

The Overview compares managed and self-directed investment returns. Account names and tax buckets do not identify who manages the investment.

## Decision Outcome

Migration 0005 adds an optional classification to each account. Supported values are managed, self-directed, and unspecified. The empty storage value means unspecified and is the default for existing accounts and imports. Classification edits use the existing audited account mutation. Lossless exports retain the classification.

The Overview displays management status alongside each account's backend-calculated return. Accounts without a classification remain in an explicit Unspecified category.
