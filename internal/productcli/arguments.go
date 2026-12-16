package productcli

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func parseGlobalOptions(args []string) (options, error) {
	var result options
	var helpRequested bool
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--json":
			if result.json {
				return options{}, usageError("--json may be specified once")
			}
			result.json = true
		case "--help", "-h":
			if helpRequested {
				return options{}, usageError("help may be specified once")
			}
			helpRequested = true
		case "--control-dir":
			if result.controlDir != "" || index+1 >= len(args) || args[index+1] == "" {
				return options{}, usageError("--control-dir requires one value")
			}
			index++
			result.controlDir = args[index]
		case "--allow-inbound-control", "--deny-inbound-control", "--replace", "--startup":
			result.args = append(result.args, args[index])
		case "--timeout":
			if index+1 >= len(args) || strings.HasPrefix(args[index+1], "--") {
				return options{}, usageError("--timeout requires one duration")
			}
			result.args = append(result.args, args[index], args[index+1])
			index++
		default:
			if strings.HasPrefix(args[index], "--") {
				return options{}, usageError("unknown option")
			}
			result.args = append(result.args, args[index])
		}
	}
	if helpRequested {
		result.args = []string{"help"}
	}
	return result, nil
}

func validateCommandArgs(args []string) error {
	switch args[0] {
	case "app":
		if len(args) == 2 && (args[1] == "repair" || args[1] == "ensure" || args[1] == "recovery-status") {
			return nil
		}
		if len(args) == 3 && (args[1] == "open" || args[1] == "connect") && validAlias(args[2]) || len(args) == 4 && (args[1] == "open-status" || args[1] == "connect-status") && validAlias(args[2]) && validHex(args[3], 32) {
			return nil
		}
		return usageError("app requires ensure, repair, open|connect ALIAS or open-status|connect-status ALIAS ID")
	case "relaunch":
		if len(args) != 1 && (len(args) != 2 || args[1] != "--startup") {
			return usageError("relaunch accepts only --startup")
		}
	case "credential":
		_, err := parseCredential(args[1:])
		return err
	case "migration":
		_, err := parseMigration(args[1:])
		return err
	case "connection":
		_, err := parseConnection(args[1:])
		return err
	case "status", "topology", "disconnect", "safe-stop", "version", "doctor", "help":
		if len(args) != 1 {
			return usageError(args[0] + " accepts no arguments")
		}
	case "diagnostics":
		if len(args) > 1 && args[1] == "wait" {
			_, err := parseWaitOptions(args[1:], "diagnostics")
			return err
		}
		if len(args) == 1 || len(args) == 2 && (args[1] == "export" || args[1] == "status") || len(args) == 3 && (args[1] == "send" || args[1] == "collect") && validAlias(args[2]) || len(args) == 4 && args[1] == "collect-status" && validAlias(args[2]) && validHex(args[3], 32) {
			return nil
		}
		return usageError("diagnostics requires export, status, send ALIAS, collect ALIAS, collect-status ALIAS ID, or wait ALIAS ID [--timeout DURATION]")
	case "connect":
		if len(args) != 2 || !validAlias(args[1]) {
			return usageError("connect requires a valid peer alias")
		}
	case "update":
		if len(args) > 1 && args[1] == "wait" {
			_, err := parseUpdateWait(args[1:])
			return err
		}
		if len(args) == 2 && (args[1] == "status" || args[1] == "verify") {
			return nil
		}
		if len(args) != 3 || (args[1] != "status" && args[1] != "features" && args[1] != "send" && args[1] != "allow" && args[1] != "deny") || !validAlias(args[2]) {
			return usageError("update requires verify, status [ALIAS], or features|send|allow|deny ALIAS")
		}
	case "clipboard":
		if len(args) != 3 || (args[1] != "status" && args[1] != "on" && args[1] != "off") || !validAlias(args[2]) {
			return usageError("clipboard requires status|on|off ALIAS")
		}
	case "trust":
		if len(args) == 2 && args[1] == "list" {
			return nil
		}
		if len(args) != 3 || args[1] != "revoke" || !validHex(args[2], 64) {
			return usageError("trust requires list or revoke FINGERPRINT")
		}
	case "pair":
		switch {
		case len(args) == 7 && (args[1] == "listen" || args[1] == "dial") && validAlias(args[2]) && validInboundOption(args[4]) && args[5] == "--replace" && validHex(args[6], 64):
			if _, err := parseConnection([]string{"set", args[2], args[3], "LEFT"}); err != nil {
				return err
			}
		case len(args) == 5 && (args[1] == "listen" || args[1] == "dial") && validAlias(args[2]) && validInboundOption(args[4]):
			if _, err := parseConnection([]string{"set", args[2], args[3], "LEFT"}); err != nil {
				return err
			}
		case len(args) == 3 && args[1] == "status" && validHex(args[2], 32):
		case len(args) == 4 && args[1] == "begin" && validAlias(args[2]) && args[3] == "--allow-inbound-control":
		case len(args) == 4 && args[1] == "confirm" && validHex(args[2], 32) && validDigits(args[3], 6):
		case len(args) == 3 && args[1] == "cancel" && validHex(args[2], 32):
		default:
			return usageError("pair requires valid listen, dial, status, confirm, or cancel arguments")
		}
	default:
		return usageError("unknown command")
	}
	return nil
}

func validAlias(value string) bool {
	if value == "" || strings.TrimSpace(value) != value || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 64 {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func validInboundOption(value string) bool {
	return value == "--allow-inbound-control" || value == "--deny-inbound-control"
}

func validHex(value string, length int) bool {
	if len(value) != length || strings.ToLower(value) != value {
		return false
	}
	for _, character := range value {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}

func validDigits(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

type usageError string
