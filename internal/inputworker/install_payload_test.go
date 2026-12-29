package inputworker

import (
	"crypto/sha256"
	"testing"
)

func TestInstallPayloadChecksBothImages(t *testing.T) {
	a, s := []byte("agent"), []byte("service")
	expected := installImages{Agent: sha256.Sum256(a), Service: sha256.Sum256(s)}
	if !matchesInstallImages(a, s, expected) {
		t.Fatal("rejected matching images")
	}
	for _, pair := range [][2][]byte{{s, a}, {s, s}, {a, a}, {nil, s}, {a, nil}} {
		if matchesInstallImages(pair[0], pair[1], expected) {
			t.Fatal("accepted incorrect pair")
		}
	}
	if matchesInstallImages(nil, s, installImages{Agent: sha256.Sum256(nil), Service: expected.Service}) {
		t.Fatal("accepted empty agent")
	}
}

func BenchmarkInstallImages(b *testing.B) {
	a, s := make([]byte, 14<<20), make([]byte, 6<<20)
	expected := installImages{Agent: sha256.Sum256(a), Service: sha256.Sum256(s)}
	b.Run("serial", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if sha256.Sum256(a) != expected.Agent || sha256.Sum256(s) != expected.Service {
				b.Fatal("mismatch")
			}
		}
	})
	b.Run("parallel", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if !matchesInstallImages(a, s, expected) {
				b.Fatal("mismatch")
			}
		}
	})
}
