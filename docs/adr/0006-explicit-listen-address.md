---
status: accepted
date: 2026-12-11
---

# Separate the listen address from remote authentication

## Context and Problem Statement

A bridge forwards traffic to the container interface. Binding only to the container's loopback interface makes the UI unreachable through the published port.

## Decision Outcome

Keep the default listener at 127.0.0.1:8420. An explicit host and port select the interface independently of authentication. Local mode keeps loopback Host and same-origin checks. Remote mode still requires TLS and a bearer token. This replaces PL-018's rejection of explicit non-loopback binds.

Publish the UI only on host loopback and give the service its own Compose network. Local mode has no authentication. Anyone with network access to the listener can supply a loopback Host header. Only use this mode on trusted networks. Never attach untrusted containers or expose this listener to a LAN.

## Considered Options

Host networking removes isolation. Requiring a bearer header on every browser request prevents ordinary browser navigation. Application-specific environment detection would make the same CLI arguments behave differently across deployments.
