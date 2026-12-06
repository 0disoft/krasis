# Resident agent operations

- Status: Historical development runbook for the unsigned Windows source build before product configuration (#14)
- Executable: `krasis-agent.exe`
- For current packages, see [Installers](../desktop/installers.md) and the [Update guide](../desktop/updates-guide.md).

## Start

The agent runs without elevation in the current interactive Windows user session. It fails closed if `LOCALAPPDATA` is missing or the ACL for the product root, identity, or control directory does not match policy. A second instance in the same session reports `already running` and does not stop or replace the existing process.

In this source build, status, diagnostics, and safe stop work. Connect and pair return `not_configured`. Do not treat this response as a successful connection.

## Clean shutdown

Ctrl+C, authenticated safe stop, and Windows lock, suspend, resume, logoff, shutdown, or display changes stop new local requests and cancel the active shared session. The session must finish cleanup and return to `LOCAL` within five seconds. A timeout is not success.

If `control\endpoint.json` or `control\auth-token` remains after shutdown, stale credential cleanup failed. The next launch issues a fresh token, but leftover files do not prove a healthy agent.

## Crash and stale ownership

Windows reclaims the mutex handle when the process crashes. The next launch can become the owner without removing a separate PID file. Crash guard and shared session cleanup are responsible for recovering active input after a crash. Acquiring the mutex does not prove that held inputs were released.

## Update handoff

This unsigned development build did not include an updater. The installer work tracked in #16 requires authenticated safe stop, verification that the agent exited and removed its control credentials, and only then replacement of the executable. An update does not forcibly take the owner mutex or kill a healthy process.
