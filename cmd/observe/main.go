// Command observe is the ObservePilot CLI.
package main

import (
	"os"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/command"
)

func main() { os.Exit(command.Execute()) }
