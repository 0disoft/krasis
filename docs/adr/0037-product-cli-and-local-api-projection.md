# ADR 0037: Product CLI and local API projection

- Status: Accepted
- Date: 2026-09-01
- Scope: product CLI, local API client, config precedence, output and exit code

## Decision

The official product CLI is `krasis-cli.exe`. `krasis.exe` is the management UI. It does not promote or
reuse `krasis-lab.exe`'s experimental commands, and does not directly own the input hook·peer
transport·trust file. All product operations are performed through the authenticated loopback API
published by `krasis-agent.exe` in the current user session.

CLI provides status, diagnostics, topology, connect/disconnect, pairing, trust list/revoke and safe stop.
The human output and `--json` output are separated, and JSON projects the versioned schema of the local
API as is. The CLI validates arguments before calling the API. It strictly checks response size limits, unknown
fields, trailing values, and schema versions.

The setting priority is `--control-dir`, `%LOCALAPPDATA%\Krasis\config.json`, the product default
`%LOCALAPPDATA%\Krasis\control`, and the endpoint/token runtime state that the agent posts in that
directory every time it runs. Do not enter tokens in environment variables or command line.

The exit code distinguishes between success, internal, usage/config, policy denial, unavailable agent,
authentication, transport/protocol, and unsafe/conflicting states. The error output only shows stable
classification and recovery behavior without duplicating the path, token, endpoint, or raw API body.

## Consequences

- CLI termination does not own the lifetime of the agent or active input sessions.
- A trust revoke calls the agent's atomic trust-store operation instead of having the CLI modify the file.
- The topology projects the current connection and trusted peers, but specifies `UNCONFIGURED` if there is
  no saved layout.
- Shell completion is deferred until a stable beta distribution path exists. The current binary does not
  install it.
