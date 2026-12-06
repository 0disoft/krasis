# Shell completion

- Status: Deferred
- Owner: [installer issue #16](https://github.com/0disoft/krasis/issues/16)
- References: [CLI command contract](command-contract.md)

The product binary does not generate or install completion scripts. PowerShell completion depends on a signed installer owning its installation, removal, and rollback. When that ownership is established, generate completion from the CLI command contract and install it in a user profile only with explicit opt-in.

Completion should suggest static command and option names only. It must not collect aliases, pairing codes, fingerprints, tokens, endpoints, or local paths in shell history or a suggestion cache.
