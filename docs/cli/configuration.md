# CLI configuration

- Status: Accepted
- Owner: product CLI
- Reference: [ADR 0037](../adr/0037-product-cli-and-local-api-projection.md)

## Windows product precedence

The product CLI selects its local control directory in this order:

1. An absolute `--control-dir` supplied for the command.
2. `controlDirectory` in `%LOCALAPPDATA%\Krasis\config.json`.
3. The default `%LOCALAPPDATA%\Krasis\control`.

Within the chosen directory, the CLI reads `endpoint.json` and `auth-token` from the running agent. Environment variables, working directories, registry entries, lab launch settings, and Phase 0 credentials are not configuration sources. Do not copy the endpoint or token into user configuration. Runtime state is refreshed after agent restart.

## User configuration

```json
{
  "schemaVersion": "krasis.cli-config/v1",
  "controlDirectory": "C:\\Users\\user\\AppData\\Local\\Krasis\\control"
}
```

The file must contain one strict JSON object and be at most 64 KiB. An unknown field, trailing value, unsupported schema, relative path, or surrounding path whitespace is rejected. A missing file uses the product defaults. The command-line override and configuration must not contain tokens or certificates.

## Runtime state

Only the agent creates or deletes the endpoint and bearer-token files. The CLI verifies their protection and schema and connects only to a loopback endpoint. A missing endpoint returns exit `4`. Invalid credentials or failed protection checks return exit `5`. The CLI does not repair, overwrite, or log those files.

## Lab boundary

`krasis-lab` uses documented explicit flags only. It does not read product settings or call the product local API. It does not promise compatibility with product CLI commands or exit codes.
