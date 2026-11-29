//go:build !windows

package hub

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// Tray mode is only on Windows (R-53W3); elsewhere `imgr tray` says so and `imgr serve` runs
// the hub.

const trayAvailable = false

func windowlessConsole(io.Writer, string) error { return nil }

func trayFatal(msg string) { fmt.Fprintln(os.Stderr, msg) }

func runTray(*Hub, func()) error { return errors.New("tray mode is only on Windows") }
