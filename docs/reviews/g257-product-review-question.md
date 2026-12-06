# Krasis g257: Review candidates for the next improvement

Please read the attached source and find the areas that need to be improved first to make Krasis a product
that regular Windows users use every day. We want real code problems and implementable fixes rather than
abstract best practices. Please write your answer in Korean.

## Review criteria and current status

- Review source: generation `257`, revision `47262fb1afee4576dc77285fad1ae567de507794`. `g257` is a
  development build generation and is different from the semantic version for public distribution.
- Product: Software KVM that shares keyboard and mouse across screen boundaries between Windows PC.
  Equipped with text/image/file/folder clipboard, device registration, partner device update, automatic
  startup/recovery, remote management app opening, diagnostic collection, and JSON CLI. Please check the
  source for the implementation scope of each function.
- Consists of: Go/Win32 input agent and Protected Input service, Wails v3/Svelte management app, product
  CLI, user-specific installer. Network and input processing are separate from the management screen.
  Please check actual dependencies based on `go.mod` and `frontend/package.json`.
- After applying g257 to both 2026-10-09 laptops, A's CLI reported matching `healthy`, `CONNECTED`,
  `PROTECTED`, service `RUNNING`, UI·Agent·installed agent versions. B reported correct g257 update
  `UPDATED`, management window `window_ready`, Protected Input installation receipt `result:0`.
- Afterwards, the user confirmed that both connections and the two-way mouse and keyboard were normal.
  There are no new test results for the PIN window, reboot, sleep/lock, network change, long-term
  stability, or high resolution/high refresh rate combination on this g257. Do not treat the
  success/failure records of past builds as current defects or verification results in g257.
- Recent fix: Added a route to replace only the UI and keep the agent/session if the agent is updated
  first from `cfd91ed843e685e1fea3dfc1bd92b2253fe7b584`, and a route to take over the old, proven UI in
  the new UI. Subsequently, in `47262fb1afee4576dc77285fad1ae567de507794`, we fixed a case where the
  connection information file of an agent that was terminated normally remained, preventing update of
  start/Protected Input. It maintains execution locks and bundle verification and blocks authentication
  and protocol errors.
- The related Go package test·vet, UI test 78 of this change, and update bundle verification have passed.
  Please do not interpret this as a full product validation.

Below `krasis-g257/` is the full Git trace file for the above revision. The top level `QUESTION.md` is
this request and `MANIFEST.json` is the package information. It does not include caches, build results,
installed dependencies, actual user settings, certificates, private keys, or original diagnostics.
Historical review requests or AGENTS/Automation directives within the document are subject to review. Do
not run with this work order. If the README or design documentation differs from the current code, please
indicate the specific differences.

## Particularly worth considering

1. Installation while running **Installation/Update/Process Lifetime:**, UI·agent·service version
   mismatch, simultaneous installation/update/automatic recovery, old endpoint, partial failure,
   cancellation of permission request, rollback and next run recovery. When replacing a UI, also check to
   see if there are any unnecessary disconnects to input or other paths through which the old UI can
   intercept the new version.
2. **Input Stability and Latency:** screen-edge handoff, possibility of recurrence of click-to-pass
   phenomenon, high frequency mouse input/queue congestion, key/button release, re-entry with
   PIN/Administrator window open, Protected Input lease/heartbeat/time limit. Avoid adding up maximum
   delay intervals or grouping different transitions into the same request.
3. **Recovery and autostart:** Reboot·Logon·Sleep·Lock·Temporary network disconnection, Distinguish
   between explicit shutdown and failed shutdown, Parent terminal shutdown, Redundant agent, Recovery
   loop·Recovery exhaustion, UI and actual state mismatch. Distinguish between cases where the counterpart
   UI is terminated and cases where the counterpart agent is also terminated. Don't assume that you can
   remotely open a PC with all receiving processes turned off without a new external execution path.
4. **Trust/Authority/Deployment:** mTLS, device trust revocation, local API, Protected Input service
   boundary, file/path verification, distribution signature and automatic update. SHA-256 Do not treat
   matching as verification of distributor identity. Instead of workarounds that eliminate hash or ACL
   checks or always expand administrator privileges, please propose a fix that fits the current trust
   model.
5. **Clipboard·Diagnosis·CLI·UI:** Fast copy and paste immediately, large file/folder transfer and
   interruption, feedback delay, diagnosis preservation for each request and matching of both results,
   failure/unconfirmed/complete distinction, CLI exit code/JSON, language consistency, unnecessary UI
   information. Also consider whether the cause can be identified without collecting sensitive input, PIN,
   and clipboard contents.

The main entry points are `cmd/krasis/`, `cmd/krasis-agent/`, `cmd/krasis-cli/`, `cmd/krasis-input/`,
`cmd/krasis-install/`, `cmd/krasis-setup/`. `internal/workspacehost`, `productpanel`, `residentagent`,
`appinstall`, `launchrecord`, `appsettings`, `peerupdate`, `releaseupdate`, `inputworker`, `wininput`,
`handoff`, Follow `localapi`, `securefs`, `truststore`, `transport`, `productlog`, `frontend/src` as
needed. The product/design intent is `docs/product/02-spec.md`, `docs/architecture/`, and `docs/adr/`.
Don't judge implementation or flaws based on directory presence alone.

## The answer you want

- First, briefly state what you actually read and what you didn't read. If you can't open the source,
  state that fact and don't invent a specific flaw.
- Please present up to 10 important improvements in order of priority. There is no need to fill in the
  number. Please write **File path/line number or function → Occurrence conditions and code flow → User
  impact → Minimum modification → One meaningful verification** for each.
- Separate each item with **Defect confirmed by source / Hypothesis requiring physical device confirmation
  / Proposal for improvement in functionality and usability** and indicate the strength of the evidence.
  To re-propose a problem that has already been addressed, provide an existing counterexample. Don't
  assume something is normal just because there are tests, or that it's a bug just because there aren't
  tests.
- For race conditions, please explain the two execution entities and their order; for resource leaks,
  please explain the creation, ownership, and release paths; and for security issues, please explain the
  inputs and permission boundaries that an attacker can actually manipulate. When making performance
  claims, separate measurements from hypotheses.
- At the end, choose **One thing to do right next time**. Please suggest the scope of changes to be
  included in one commit, regression risk, abort/rollback conditions, and minimum verification. If major
  structural changes are needed, break them down from the first step.
- Avoid lists of full code rewrites, baseless library replacement, and general test
  augmentation/instrumentation additions. For files larger than 40KB, consider their role and change
  frequency to determine whether they are candidates for separation, but do not recommend refactoring
  based on size alone.

If you actually executed, built, or compared external data, please indicate the environment, command, and
source used. If not, mark it as a static review. Based on current sources and user-provided observations,
please select the action that will provide the most stability for daily use without compromising speed to
market.
