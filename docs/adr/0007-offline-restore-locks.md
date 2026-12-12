---
status: accepted
date: 2026-12-11
---

# Coordinate vault access during offline restore

## Context and Problem Statement

A clean sidecar check cannot prevent another client from opening SQLite before the replacement. Locking the database inode would lose protection across rename.

## Decision Outcome

Keep a persistent sibling lock file for each file-backed vault. Hold a shared operating system lock from before SQLite opens through close. Restore takes nonblocking exclusive locks on the source and destination before checking sidecars, verifying, saving the safety copy and replacing the file. Close releases the locks even on failure. Never unlink the lock file during normal operation.

All clients must use the same filesystem paths and a filesystem supporting local locks. Stop external SQLite clients and older binaries throughout restore. The lock is advisory and cannot coordinate unrelated programs or hard-link aliases. Both directories must permit creation of lock files.

## Considered Options

Sidecar checks alone leave a race. A create-only marker can prevent recovery after a crash. Kernel-managed locks release when the process exits.
