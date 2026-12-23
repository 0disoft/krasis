package agent

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"testing"
)

var yieldLoadCPU = func() {}

// Only the external stability runner owns this process. Closing its pipe
// (including parent exit) stops the load independently of session cleanup.
func TestLoadHostCPU(t *testing.T) {
	if os.Getenv("KRASIS_LOAD_HOST") != "1" {
		t.Skip("run scripts/test-load.py --stability")
	}
	n := runtime.NumCPU()
	if n > 64 {
		t.Fatal("host saturation requires at most 64 logical CPUs")
	}
	runtime.GOMAXPROCS(n)
	yield := yieldLoadCPU
	if os.Getenv("KRASIS_LOAD_CONTINUOUS") == "1" {
		yield = func() {}
	}
	stop := make(chan struct{})
	var group, ready sync.WaitGroup
	ready.Add(n)
	for range n {
		group.Go(func() {
			ready.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = cpuLoad(0)
					yield()
				}
			}
		})
	}
	ready.Wait()
	fmt.Println("LOAD_READY")
	_, err := io.Copy(io.Discard, os.Stdin)
	close(stop)
	group.Wait()
	if err != nil {
		t.Fatal(err)
	}
}
