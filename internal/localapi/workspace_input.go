package localapi

// WorkspaceInput is opt-in so older strict status clients retain their wire shape.
type WorkspaceInput struct {
	State string                        `json:"state,omitempty"`
	Peers map[string]WorkspacePeerInput `json:"peers,omitempty"`
}

type WorkspacePeerInput struct {
	InputConnected bool                   `json:"inputConnected,omitempty"` // v5 only
	Online         bool                   `json:"online,omitempty"`         // v5 only
	LastSeenMillis int64                  `json:"lastSeenMillis,omitempty"` // v5 only
	State          string                 `json:"state,omitempty"`
	Platform       string                 `json:"platform,omitempty"`
	Features       *WorkspacePeerFeatures `json:"features,omitempty"`
}

// WorkspacePeerFeatures is returned by v2 and later. Placement is v3-only.
// Capabilities describe the implementation. Readiness is a recent observation,
// never permission to start a session, move clipboard data or transfer updates.
type WorkspacePeerFeatures struct {
	OverlapAvailable  bool   `json:"overlapAvailable,omitempty"` // v4 only
	EdgeProfile       string `json:"edgeProfile,omitempty"`      // v4 only
	VerticalLayout    bool   `json:"verticalLayout,omitempty"`
	Layout            string `json:"layout,omitempty"`
	Placement         string `json:"placement,omitempty"`
	ImageClipboard    bool   `json:"imageClipboard,omitempty"`
	DeviceFiles       bool   `json:"deviceFiles,omitempty"`
	ReleaseUpdates    string `json:"releaseUpdates,omitempty"`
	ClipboardReady    bool   `json:"clipboardReady"`
	PeerUpdateAllowed bool   `json:"peerUpdateAllowed"`
}
