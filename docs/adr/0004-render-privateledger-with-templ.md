---
status: accepted
date: 2026-12-10
---

# Build the web shell with templ, templUI, and Tailwind

## Context and Problem Statement

PrivateLedger needs a same-origin interface for the local JSON API. Brian selected templ, templUI, and Tailwind and identified the BKit API template as a build reference.

## Decision Outcome

The web build renders the templ shell with pinned templUI components, compiles Tailwind CSS, and copies browser modules into `web/dist`. The existing Go listener serves those assets and the JSON API on the same origin. The frontend toolchain lives in a separate module, so the CLI and vault can still build without Node or UI packages.

Small browser modules handle interaction and display. Financial calculations and authoritative values come from the ledger API. Privacy mode stores only its on/off preference in browser storage.

## Considered Options

- The earlier React/Vite proposal required a separate frontend runtime and was superseded by the templ stack.
- Embedding UI assets in the core binary would require regenerating the web build whenever CLI-only builds run.
