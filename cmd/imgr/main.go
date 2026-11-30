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
	if len(os.Args) > 1 && os.Args[1] == "tray" {
		// the hub in the Windows notification area, with no console (R-53W3)
		os.Exit(hub.TrayMain(os.Args[2:]))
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
	if len(os.Args) > 1 && os.Args[1] == "capture-session" {
		// local: session transcripts copied into the private record, with no hub (R-PJP0).
		// The kit's hooks run in the hub's runs too, so it isn't refused there.
		os.Exit(kit.CaptureMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "record-secrets" {
		// local: secrets in the private record listed masked, ignored or scrubbed (R-PJP0)
		if cli.AsWorker() && kit.SecretsWrites(os.Args[2:]) {
			fmt.Fprintln(os.Stderr, cli.SecretsRefusedInRun)
			os.Exit(1)
		}
		os.Exit(kit.SecretsMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "init" {
		// local: a new project set up from the kit files built into imgr, with no hub (R-2C9H)
		if cli.AsWorker() && kit.InitWrites(os.Args[2:]) {
			// The one exception: a project's steward onboarding its own project, which has no
			// intent-kit, once the owner has said yes in the chat (D-43CR).
			why := "only the owner sets a project up"
			if cli.Role() == "steward" {
				wd, _ := os.Getwd()
				why = kit.InitStewardRefusal(os.Args[2:], wd, os.Getenv("IMGR_PROJECT"))
			}
			if why != "" {
				fmt.Fprintln(os.Stderr, "imgr init: refused inside a run the hub started: "+why+". "+
					"imgr init --help, --guide, --method and --dry-run change nothing and are allowed.")
				os.Exit(1)
			}
		}
		os.Exit(kit.InitMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && (os.Args[1] == "kit" || os.Args[1] == "land" || os.Args[1] == "sync") {
		// local: the kit's setup checks and rules, landing and syncing, with no hub (R-PJP0)
		cmd, args := os.Args[1], os.Args[2:]
		writes := map[string]func([]string) bool{"kit": kit.KitWrites, "land": kit.LandWrites, "sync": kit.SyncWrites}[cmd]
		if cli.AsWorker() && writes(args) {
			fmt.Fprintln(os.Stderr, "imgr "+cmd+": "+cli.KitRefusedInRun)
			os.Exit(1)
		}
		run := map[string]func([]string) int{"kit": kit.KitMain, "land": kit.LandMain, "sync": kit.SyncMain}[cmd]
		os.Exit(run(args))
	}
	os.Exit(cli.Main(os.Args[1:]))
}
