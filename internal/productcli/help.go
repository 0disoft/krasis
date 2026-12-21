package productcli

const helpSchema = "krasis.cli.help/v1"

type helpCommand struct {
	Usage         string `json:"usage"`
	Summary       string `json:"summary"`
	RequiresAgent bool   `json:"requiresAgent"`
	ChangesState  bool   `json:"changesState"`
}

type helpResult struct {
	SchemaVersion string        `json:"schemaVersion"`
	Commands      []helpCommand `json:"commands"`
}

// Keep each callable leaf visible to scripts; a parent command can mix reads and writes.
func commandHelp() helpResult {
	return helpResult{SchemaVersion: helpSchema, Commands: []helpCommand{
		{"help", "List commands and their effects", false, false},
		{"version", "Show CLI build and optional running agent build", false, false},
		{"relaunch", "Open the last product UI without a running agent", false, true},
		{"app repair", "Rebuild recovery entrypoints from this verified product bundle", false, true},
		{"app ensure", "Recover a missing agent when automatic startup is enabled", false, true},
		{"app recovery-status", "Read the last automatic recovery receipt and scheduled task status", false, false},
		{"app open ALIAS", "Open the remembered UI on a trusted PC and wait for window readiness", true, true},
		{"app open-status ALIAS ID", "Read a peer UI launch request result", true, false},
		{"app connect ALIAS", "Ask a trusted PC to connect back using its saved profile; wait for connected receipt", true, true},
		{"app connect-status ALIAS ID", "Read the exact peer connection receipt without repeating the request", true, false},
		{"doctor", "Check UI, agent, installation and service without changing state", false, false},
		{"status", "Read connection state", true, false},
		{"migration layout-preview REV", "Compare saved geometry with the current pair without restoring", true, false},
		{"migration pair-status", "Read the isolated pair decision without showing device identities", true, false},
		{"migration check", "Check v1 migration without changing the active workspace", true, false},
		{"migration status [OP]", "Show the current or a recent v1 staging receipt", true, false},
		{"migration stage REV OP PLAN", "Write an isolated v1 proposal without activation", true, true},
		{"migration rollback REV OP", "Clear the staged proposal without changing active settings", true, true},
		{"topology", "Read device layout", true, false},
		{"diagnostics", "Read live diagnostic counters", true, false},
		{"diagnostics status", "Read latest local diagnostic transfer state", true, false},
		{"diagnostics export", "Save sanitized local support file", false, true},
		{"diagnostics send ALIAS", "Queue sanitized diagnostics to a trusted peer", true, true},
		{"diagnostics collect ALIAS", "Export both PCs' diagnostics to this PC", true, true},
		{"diagnostics collect-status ALIAS ID", "Read a collection request's progress", true, false},
		{"diagnostics wait ALIAS ID [--timeout DURATION]", "Wait for both diagnostic files from one request; default 2m, maximum 10m", true, false},
		{"trust list", "List trusted devices", true, false},
		{"connection show ALIAS", "Read saved peer address and exit edge", true, false},
		{"credential show LISTENER|CONNECTOR", "Read local credential status", true, false},
		{"update verify", "Validate current update bundle offline", false, false},
		{"update status", "Read local update transfer state", true, false},
		{"update features ALIAS", "Inspect negotiated file capabilities", true, false},
		{"update status ALIAS", "Read peer version and update permission", true, false},
		{"update wait ALIAS ID [--timeout DURATION]", "Wait for one update's verified application; default 2m, maximum 10m", true, false},
		{"clipboard status ALIAS", "Read clipboard sharing state", true, false},
		{"pair status PAIRING_ID", "Read pairing job state", true, false},
		{"connect ALIAS", "Connect to a configured peer", true, true},
		{"disconnect", "Disconnect the active peer", true, true},
		{"safe-stop", "Stop agent and active session", true, true},
		{"connection set ALIAS IP:PORT LEFT|RIGHT", "Save peer address and exit edge", true, true},
		{"credential renew LISTENER|CONNECTOR EXPECTED_FINGERPRINT", "Replace the role key; requires pairing again (certificates renew automatically)", true, true},
		{"clipboard on ALIAS", "Share future clipboard content", true, true},
		{"clipboard off ALIAS", "Stop clipboard sharing", true, true},
		{"update send ALIAS", "Queue current bundle to a trusted peer", true, true},
		{"update allow ALIAS", "Allow peer updates to this PC", true, true},
		{"update deny ALIAS", "Block peer updates to this PC", true, true},
		{"trust revoke FINGERPRINT", "Revoke trusted device", true, true},
		{"pair listen ALIAS IP:PORT --allow-inbound-control|--deny-inbound-control [--replace FINGERPRINT]", "Wait for explicit pairing", true, true},
		{"pair dial ALIAS IP:PORT --allow-inbound-control|--deny-inbound-control [--replace FINGERPRINT]", "Start explicit pairing", true, true},
		{"pair begin ALIAS --allow-inbound-control", "Start local pairing job", true, true},
		{"pair confirm PAIRING_ID CODE", "Confirm pairing code", true, true},
		{"pair cancel PAIRING_ID", "Cancel pairing job", true, true},
	}}
}
