// imgr is the Intent Manager: the hub (imgr serve) and its command-line client in one binary.
package main

import (
	"os"

	"intent-mgr/internal/cli"
	"intent-mgr/internal/guard"
	"intent-mgr/internal/hub"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "guard" {
		os.Exit(guard.HookMain(os.Stdin, os.Stdout))
	}
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		os.Exit(hub.ServeMain(os.Args[2:]))
	}
	os.Exit(cli.Main(os.Args[1:]))
}
