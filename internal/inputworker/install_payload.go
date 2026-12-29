package inputworker

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/pe"
	"encoding/hex"
)

// Constructed by a trusted installer from its embedded, independently approved
// images. There is deliberately no path, manifest or RPC-based constructor.
type installPayload struct {
	images installImages
	agent  []byte
	input  []byte
}

func pinnedInstallPayload(agent, input []byte, expected installImages) (*installPayload, error) {
	if !matchesInstallImages(agent, input, expected) {
		return nil, ErrAuthority
	}
	var revision string
	for index, image := range [][]byte{agent, input} {
		executable, err := pe.NewFile(bytes.NewReader(image))
		if err != nil {
			return nil, ErrAuthority
		}
		_, amd64 := executable.OptionalHeader.(*pe.OptionalHeader64)
		machine := executable.FileHeader.Machine
		_ = executable.Close()
		if !amd64 || machine != pe.IMAGE_FILE_MACHINE_AMD64 {
			return nil, ErrAuthority
		}
		info, err := buildinfo.Read(bytes.NewReader(image))
		if err != nil {
			return nil, ErrAuthority
		}
		command := "krasis-agent"
		if index == 1 {
			command = "krasis-input"
		}
		if info.Path != "github.com/0disoft/krasis/cmd/"+command {
			return nil, ErrAuthority
		}
		settings := map[string]string{}
		for _, setting := range info.Settings {
			settings[setting.Key] = setting.Value
		}
		revisionBytes, revisionErr := hex.DecodeString(settings["vcs.revision"])
		if settings["GOOS"] != "windows" || settings["GOARCH"] != "amd64" || settings["CGO_ENABLED"] != "0" || settings["vcs"] != "git" || settings["vcs.modified"] != "false" || revisionErr != nil || len(revisionBytes) != 20 {
			return nil, ErrAuthority
		}
		if index == 0 {
			revision = settings["vcs.revision"]
		} else if revision != settings["vcs.revision"] {
			return nil, ErrAuthority
		}
	}
	return &installPayload{images: expected, agent: bytes.Clone(agent), input: bytes.Clone(input)}, nil
}

func (payload *installPayload) valid() bool {
	return payload != nil && matchesInstallImages(payload.agent, payload.input, payload.images)
}

func matchesInstallImages(agent, input []byte, expected installImages) bool {
	if !expected.valid() || len(agent) == 0 || len(input) == 0 || len(agent) > 60<<20 || len(input) > 60<<20 {
		return false
	}
	service := make(chan [sha256.Size]byte, 1)
	go func() { service <- sha256.Sum256(input) }()
	agentHash := sha256.Sum256(agent)
	serviceHash := <-service
	return agentHash == expected.Agent && serviceHash == expected.Service
}
