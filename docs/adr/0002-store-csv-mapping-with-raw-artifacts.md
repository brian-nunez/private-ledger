---
status: accepted
date: 2026-12-10
---

# Store the CSV mapping with each raw artifact

## Context and Problem Statement

The same CSV bytes can represent different accounts or amounts depending on the mapping profile. A staged batch can be committed later in another process. Replay also runs from the vault after the original profile file may have moved.

## Decision Outcome

Migration 0003 adds the validated mapping as `profile_json` on the immutable raw artifact. Staging writes the mapping in the same transaction as the raw bytes and batch. Commit and replay reconstruct the CSV decoder from the stored mapping. The raw-byte SHA-256 still identifies the artifact. Staging the same bytes with a different profile fails before creating a batch.

Lossless exports that include raw artifacts also include their profiles. Existing JSON artifacts and older exports use an empty profile. Legacy CSV artifacts without a stored mapping retain their bytes, and commit and replay report the missing mapping.

## Considered Options

- Storing a profile path would make commit and replay depend on a file outside the vault.
- Storing decoded rows would preserve one interpretation but would prevent replay from independently decoding the original bytes with the original mapping.
