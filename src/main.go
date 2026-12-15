// hub — harness-hub manager (single static binary).
package main

import (
	"os"

	"hub/internal/cli"
)

func main() { os.Exit(cli.Run(os.Args[1:])) }
