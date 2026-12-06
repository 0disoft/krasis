# Architecture

Krasis uses a single Go module. The resident agent owns input, connections, device identity, control leases, and recovery. The CLI and Wails/Svelte desktop app use the same local application API. Neither owns the real-time input path.

## Layers

- **Domain** — sessions, control leases, epochs, held input, and handoff state.
- **Application** — pairing, connection, handoff, disconnect, and recovery use cases.
- **Adapters** — platform input, networking, identity storage, local IPC, and diagnostics.
- **Interfaces** — desktop and tray UI, CLI, and settings.

The domain and application layers do not import Win32, Wails, Svelte, or concrete transport libraries.

## Runtime behavior

A platform adapter normalizes physical input into domain events. Input remains local when there is no active lease. Krasis suppresses local input and forwards it only after it confirms that the destination is ready and the lease is valid. If it cannot establish that input is safe, it stops forwarding, releases held input through the recovery path, and returns to local control.

An ordered, mutually authenticated peer stream carries input. The independent Phase 0 crash guard is part of the recovery design. Platform capabilities, process and installer layouts, and performance targets still need the evidence defined in the [architecture decisions](docs/adr/README.md) and [runtime flow](docs/architecture/02-runtime-flow.md).
