//go:build linux && desktop

package main

import (
	"github.com/0disoft/krasis/internal/workspacehost"
	"log"
)

func main() {
	if err := workspacehost.Run(); err != nil {
		log.Fatal(err)
	}
}
