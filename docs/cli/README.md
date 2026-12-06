# Command-line interface

Use `krasis-cli.exe` on Windows or `krasis-cli` on Linux. The CLI uses the resident agent's authenticated management API for status, diagnostics, pairing, trust, connection management, and safe shutdown. It does not install input hooks, mutate trust files directly, or own the peer session. The desktop app is `krasis.exe` on Windows and `krasis` on Linux.

The separate `krasis-lab.exe` executable collects Phase 0 evidence. It does not read the product configuration or promise compatibility with the product CLI.

Keep the CLI and agent from the same installation. An unsupported local API schema is rejected with exit code `6`. A successful build for another OS version or architecture is not evidence that it is supported.

- [Commands and arguments](command-contract.md)
- [Configuration and precedence](configuration.md)
- [Output and exit codes](output-and-exit-codes.md)
- [Shell completion](shell-completion.md)

The CLI does not print private keys, certificate bodies, tokens, endpoints, usernames, absolute control paths, or raw API errors. Fingerprints and pairing confirmation codes appear only in commands where the user explicitly requested them.
