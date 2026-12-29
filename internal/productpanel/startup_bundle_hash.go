package productpanel

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"sync"
)

const maxStartupImageBytes int64 = 64 << 20

var errStartupBundleFile = errors.New("invalid bundle file")

// Enforce the limit on bytes read, even if an opened image grows after Stat.
// Hashing retains only io.Copy's fixed buffer, never the complete executable.
func hashStartupBundleImage(reader io.Reader) ([sha256.Size]byte, error) {
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(reader, maxStartupImageBytes+1))
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	if n > maxStartupImageBytes {
		return [sha256.Size]byte{}, errStartupBundleFile
	}
	var digest [sha256.Size]byte
	hash.Sum(digest[:0])
	return digest, nil
}

// Keep the proof scoped to one startup. Compare open file identities under
// the lock, so a cancelled health worker cannot reuse a released pin.
type startupAgentProof struct {
	mu     sync.Mutex
	file   *os.File
	digest [sha256.Size]byte
}

// prehash takes ownership of a write/delete-protected handle. This is only
// a digest; the manifest, executable identity and build still need checking.
func (p *startupAgentProof) prehash(file *os.File) func() {
	digest, err := hashStartupBundleImage(file)
	if err != nil {
		file.Close()
		return nil
	}
	release := p.hold(file, digest)
	return func() {
		release()
		file.Close()
	}
}

func (p *startupAgentProof) hold(file *os.File, digest [sha256.Size]byte) func() {
	p.mu.Lock()
	p.file, p.digest = file, digest
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		if p.file == file {
			p.file, p.digest = nil, [sha256.Size]byte{}
		}
		p.mu.Unlock()
	}
}

func (p *startupAgentProof) hash(file *os.File) ([sha256.Size]byte, error) {
	if p != nil {
		p.mu.Lock()
		if p.file != nil {
			pinned, first := p.file.Stat()
			current, second := file.Stat()
			if first == nil && second == nil && os.SameFile(pinned, current) {
				sum := p.digest
				p.mu.Unlock()
				return sum, nil
			}
		}
		p.mu.Unlock()
	}
	return hashStartupBundleImage(file)
}

// Wait for both reads before the caller can release either file pin.
func hashStartupPair(ui, agent io.Reader) ([sha256.Size]byte, [sha256.Size]byte, error) {
	var uiHash [sha256.Size]byte
	var uiErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		uiHash, uiErr = hashStartupBundleImage(ui)
	}()
	agentHash, agentErr := hashStartupBundleImage(agent)
	<-done
	return uiHash, agentHash, errors.Join(uiErr, agentErr)
}
