package productcli

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/peerupdate"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func writeHuman(output io.Writer, value any) {
	switch item := value.(type) {
	case appRepairResult:
		fmt.Fprintf(output, "앱 복구 경로: %s\n", item.Code)
		if item.Stage != "" {
			fmt.Fprintf(output, "단계: %s\n", item.Stage)
		}
	case appOpenResult:
		if item.SchemaVersion == peerConnectSchema {
			fmt.Fprintf(output, "상대 기기 연결 요청 %s\n", item.Code)
		} else {
			fmt.Fprintf(output, "상대 앱 열기: %s\n", item.Code)
		}
		if item.ID != "" {
			fmt.Fprintf(output, "Request: %s\n", item.ID)
		}
	case recoveryStatusResult:
		fmt.Fprintf(output, "자동 복구 작업 %s\n복구 기록 %s\n", item.Task, item.Code)
		if last := item.LastRun; last != nil {
			printEvent := func(label, at, code string, generation int, state string) {
				fmt.Fprintf(output, "%s %s · %s", label, at, code)
				if generation > 0 {
					fmt.Fprintf(output, " · g%d", generation)
				}
				if state != "" {
					fmt.Fprintf(output, " · %s", state)
				}
				fmt.Fprintln(output)
			}
			printEvent("최근 실행", last.Time, last.Code, last.Generation, last.AgentState)
			if f := last.LastFailure; f != nil {
				printEvent("최근 실패", f.Time, f.Code, f.Generation, f.AgentState)
			}
			if last.HistoryIncomplete {
				fmt.Fprintln(output, "이전 복구 기록이 일부 누락되었을 수 있습니다.")
			}
		}
	case relaunchResult:
		fmt.Fprintf(output, "앱 열기: %s\n", item.Code)
	case helpResult:
		fmt.Fprintln(output, "Krasis CLI commands:")
		for _, command := range item.Commands {
			fmt.Fprintf(output, "  %-55s %s\n", command.Usage, command.Summary)
		}
		fmt.Fprintln(output, "Use --json for agent and state-change flags.")
	case localapi.CredentialResult:
		fmt.Fprintf(output, "%s: %s\n", item.Status, item.Code)
		if item.Info != nil {
			fmt.Fprintf(output, "Role: %s\nFingerprint: %s\nExpires: %v\nExpired: %t\n", item.Info.Role, item.Info.Fingerprint, item.Info.NotAfter, item.Info.Expired)
		}
		if item.Code == "credential_renewed_repair_required" {
			fmt.Fprintln(output, "Re-pair with each peer before connecting; remote trust was not changed.")
		}
	case versionResult:
		fmt.Fprintf(output, "CLI: g%d %s\nAgent: %s", item.CLIGeneration, item.CLIBuild, item.AgentState)
		if item.AgentState == "RUNNING" {
			fmt.Fprintf(output, " g%d %s (protocol %d)", item.AgentGeneration, item.AgentBuild, item.AgentProtocol)
		}
		fmt.Fprintln(output)
	case doctorResult:
		fmt.Fprintf(output, "진단: %s\n에이전트: %s\n연결: %s\nCLI: g%d\n", doctorHumanState(item.Code), doctorHumanState(item.Agent), doctorHumanState(item.Connection), item.CLIGeneration)
		if item.AgentGeneration > 0 {
			fmt.Fprintf(output, "실행 에이전트: g%d\n", item.AgentGeneration)
		}
		fmt.Fprintf(output, "프로토콜: %s\n", doctorHumanState(item.Protocol))
		if item.PeerAlias != "" {
			fmt.Fprintf(output, "상대: %s\n", item.PeerAlias)
		}
		for _, check := range item.Checks {
			fmt.Fprintf(output, "%s: %s\n", doctorHumanCheck(check.Name), doctorHumanState(check.State))
		}
		for _, action := range item.NextActions {
			fmt.Fprintf(output, "다음: %s\n", action.Message)
		}
	case updateWaitResult:
		fmt.Fprintf(output, "상대 %s 업데이트: %s (%s)\n", item.PeerAlias, item.Code, item.TransferState)
		if item.Code == "updated" {
			fmt.Fprintf(output, "적용 확인: g%d · %s\n", item.Generation, item.Revision)
		}
		if item.Code == "timeout" || item.Code == "outcome_unknown" || item.Code == "agent_changed" {
			fmt.Fprintln(output, "적용 여부를 확인하지 못했습니다. 다시 보내기 전에 상대 버전을 확인하세요.")
		}
	case peerupdate.FeatureReport:
		fmt.Fprintf(output, "Files %s · resume %t · batch %t · pacing %t · large %t\n", item.Files, item.Resume, item.Batch, item.Pacing, item.Large)
	case updateStatusResult:
		fmt.Fprintf(output, "Local: g%d %s\nPeer %s: %s", item.LocalGeneration, item.LocalBuild, item.PeerAlias, item.PeerState)
		if item.PeerState == "ONLINE" {
			fmt.Fprintf(output, " g%d %s", item.PeerGeneration, item.PeerBuild)
		}
		fmt.Fprintf(output, "\nPeer permits updates: %t\nReceive allowed: %t\nTransfer: %s\n", item.PeerAllowsUpdate, item.ReceiveAllowed, item.TransferState)
	case updatePermissionResult:
		state := "unknown"
		if item.ReceiveAllowed != nil {
			state = fmt.Sprint(*item.ReceiveAllowed)
		}
		fmt.Fprintf(output, "Receive updates from %s: %s (%s)\n", item.PeerAlias, state, item.Code)
	case updateVerifyResult:
		fmt.Fprintf(output, "Update bundle: %s", item.Code)
		if item.Valid {
			fmt.Fprintf(output, " (g%d %s, %d bytes)", item.Generation, item.Revision, item.SizeBytes)
		}
		fmt.Fprintln(output)
	case localapi.UpdateResult:
		fmt.Fprintf(output, "Update: %s\nTransfer: %s\n", item.Code, item.Status.State)
	case clipboardState:
		fmt.Fprintf(output, "Clipboard %s: enabled=%t (%s)\n", item.PeerAlias, item.Enabled, item.Code)
		if item.OtherPeerActive {
			fmt.Fprintln(output, "Another peer has clipboard sharing enabled.")
		}
	case localapi.ConnectionResult:
		fmt.Fprintf(output, "%s: %s\n", item.Status, item.Code)
		if item.Profile != nil {
			fmt.Fprintf(output, "Address: %s\nLocal exit edge: %s\nFingerprint: %s\n", item.Profile.Address, item.Profile.Edge, item.Profile.Fingerprint)
		}
	case localapi.Status:
		fmt.Fprintf(output, "State: %s\n", item.State)
		if item.PeerAlias != "" {
			fmt.Fprintf(output, "Peer: %s\n", item.PeerAlias)
		}
		fmt.Fprintf(output, "Actions: %s\n", strings.Join(item.Actions, ", "))
	case localapi.Diagnostics:
		fmt.Fprintf(output, "State: %s\n", item.State)
		keys := make([]string, 0, len(item.Counters))
		for key := range item.Counters {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			fmt.Fprintf(output, "%s: %d\n", key, item.Counters[key])
		}
	case diagnosticsExportResult:
		fmt.Fprintf(output, "Diagnostics: %s\n", item.Code)
		if item.Path != "" {
			fmt.Fprintf(output, "File: %s\n", item.Path)
		}
	case diagnosticTransferResult:
		fmt.Fprintf(output, "Diagnostics: %s\n", item.Code)
		if item.PeerAlias != "" {
			fmt.Fprintf(output, "Peer: %s\n", item.PeerAlias)
		}
		if item.Transfer != "" {
			fmt.Fprintf(output, "Latest transfer: %s\n", item.Transfer)
		}
	case diagnosticCollectionResult:
		fmt.Fprintf(output, "Diagnostics: %s\nPeer: %s\n", item.Code, item.PeerAlias)
		if item.Message != "" {
			fmt.Fprintln(output, item.Message)
		}
		if item.ID != "" {
			fmt.Fprintf(output, "Request: %s\n", item.ID)
		}
		if item.LocalPath != "" {
			fmt.Fprintf(output, "This PC: %s\n", item.LocalPath)
		}
		if item.PeerPath != "" {
			fmt.Fprintf(output, "Peer copy: %s\n", item.PeerPath)
		}
	case localapi.Trust:
		fmt.Fprintf(output, "Trust revision: %d\n", item.Revision)
		for _, peer := range item.Peers {
			fmt.Fprintf(output, "%s %s inbound=%t revoked=%t fingerprint=%s\n", peer.Alias, peer.Role, peer.AllowInboundControl, peer.Revoked, peer.Fingerprint)
		}
	case v1.Report:
		if item.LayoutRevision != 0 {
			fmt.Fprintf(output, "Pair %s, layout revision %d, pending=%t\n", item.Code, item.LayoutRevision, item.LayoutPending)
			if item.ReplacementState != "" {
				fmt.Fprintf(output, "Device replacement %s, key generations local=%d remote=%d\n", item.ReplacementState, item.LocalKeyGeneration, item.RemoteKeyGeneration)
			}
			if item.OldestLayoutRevision != 0 {
				fmt.Fprintf(output, "Saved revisions %d through %d\n", item.OldestLayoutRevision, item.LayoutRevision-1)
			}
			if item.PreviewRevision != 0 {
				fmt.Fprintf(output, "Preview %d, unavailable devices %d, unconfirmed displays %d, plan changed=%t\n", item.PreviewRevision, item.UnavailableDevices, item.UnconfirmedDisplays, item.Outdated)
				fmt.Fprintln(output, "Uses saved display confirmations. Physical screens have not been probed.")
			}
			return
		}
		if item.Outdated {
			fmt.Fprintln(output, "Staged proposal is outdated. Review the new plan.")
		}
		if strings.HasPrefix(item.Code, "previous_") {
			fmt.Fprintf(output, "Historical receipt %s, revision %d, operation %s, plan %s\n", item.Code, item.Revision, item.Operation, item.Plan)
			return
		}
		fmt.Fprintf(output, "Migration %s, revision %d, staged=%t\nDevices %d, spaces %d, proposed routes %d, conflicts %d, missing %d, permissions to review %d, revoked %d\n", item.Code, item.Revision, item.Staged, item.Devices, item.Spaces, item.Routes, item.Conflicts, item.Missing, item.Review, item.Revoked)
		if item.Plan != "" {
			fmt.Fprintln(output, "Plan", item.Plan)
		}
		if item.Operation != "" {
			fmt.Fprintln(output, "Operation", item.Operation)
		}
	case localapi.Topology:
		fmt.Fprintf(output, "State: %s\nLayout: %s\n", item.State, item.Layout)
		for _, peer := range item.Peers {
			fmt.Fprintf(output, "%s connected=%t inbound=%t\n", peer.Alias, peer.Connected, peer.AllowInboundControl)
		}
	case localapi.OperationResult:
		fmt.Fprintf(output, "%s: %s\n", item.Status, item.Code)
		if item.PairingID != "" {
			fmt.Fprintf(output, "Pairing ID: %s\n", item.PairingID)
		}
		if item.Confirmation != "" {
			fmt.Fprintf(output, "Confirmation code: %s\n", item.Confirmation)
		}
		switch item.Code {
		case "connect_started_resume_save_failed":
			fmt.Fprintln(output, "Connection was started, but automatic reconnect settings were not saved. Do not repeat CONNECT while it is active.")
		case "pairing_completed":
			fmt.Fprintln(output, "Local trust commit succeeded; remote outcome is unknown. Check pair status on both devices before connecting.")
		case "pairing_commit_uncertain":
			fmt.Fprintln(output, "Local trust commit outcome is uncertain; remote outcome is unknown. Do not connect or repeat pairing yet. Check pair status and trust list on both devices.")
		case "pairing_failed", "pairing_expired", "pairing_cancelled":
			fmt.Fprintln(output, "This job did not attempt a local trust commit; existing trust may still exist and the remote outcome is unknown. Check pair status and trust list on both devices before retrying.")
		case "confirmation_submitted", "confirmation_already_submitted":
			fmt.Fprintln(output, "Confirmation was submitted, not completed. Query pair status with the same local job ID; do not start a new pairing job.")
		}
	}
}
