package localapi

// WorkspaceInput is opt-in so older strict status clients retain their wire shape.
type WorkspaceInput struct {
	State string                        `json:"state,omitempty"`
	Peers map[string]WorkspacePeerInput `json:"peers,omitempty"`
}

type WorkspacePeerInput struct {
	State    string                 `json:"state,omitempty"`
	Platform string                 `json:"platform,omitempty"`
	Features *WorkspacePeerFeatures `json:"features,omitempty"`
}

// WorkspacePeerFeatures is returned only by the v2 workspace projection.
// Capabilities describe the implementation. Readiness is a recent observation,
// never permission to start a session, move clipboard data or transfer updates.
type WorkspacePeerFeatures struct {
	VerticalLayout    bool   `json:"verticalLayout,omitempty"`
	Layout            string `json:"layout,omitempty"`
	ImageClipboard    bool   `json:"imageClipboard,omitempty"`
	ReleaseUpdates    string `json:"releaseUpdates,omitempty"`
	ClipboardReady    bool   `json:"clipboardReady"`
	PeerUpdateAllowed bool   `json:"peerUpdateAllowed"`
}
