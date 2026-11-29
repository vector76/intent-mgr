// imgr is the Intent Manager: the hub (imgr serve) and its command-line client in one binary.
package main

import (
	"fmt"
	"os"

	"intent-mgr/internal/cli"
	"intent-mgr/internal/guard"
	"intent-mgr/internal/hub"
	"intent-mgr/internal/kit"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "guard" {
		os.Exit(guard.HookMain(os.Stdin, os.Stdout))
	}
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		os.Exit(hub.ServeMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "entry" {
		// local: the kit's entries and document commits, with no hub (R-PJP0)
		if cli.AsWorker() && !cli.EntryAllowedInRun(os.Args[2:]) {
			fmt.Fprintln(os.Stderr, cli.EntryRefusedInRun)
			os.Exit(1)
		}
		os.Exit(kit.Main(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "extract" {
		// local: intent captured from a plain session's transcript, with no hub (R-PJP0)
		if cli.AsWorker() && kit.ExtractWrites(os.Args[2:]) {
			fmt.Fprintln(os.Stderr, cli.ExtractRefusedInRun)
			os.Exit(1)
		}
		os.Exit(kit.ExtractMain(os.Args[2:]))
	}
	os.Exit(cli.Main(os.Args[1:]))
}
