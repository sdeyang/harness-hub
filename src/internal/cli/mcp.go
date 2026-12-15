// MCP server command family. `hub mcp serve` runs the stdio JSON-RPC MCP
// server. The bare family command `hub mcp` stays NOT_IMPLEMENTED (rc=3):
// the P1 gate asserts every bare family command is unimplemented, and the
// same precedent holds for `hub update` and `hub session`.
package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"hub/internal/mcp"
)

func cmdMCP(rootFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "NOT_IMPLEMENTED: hub mcp (subcommands implemented so far: serve)")
		return 3
	}
	switch args[0] {
	case "serve":
		fs := flag.NewFlagSet("mcp serve", flag.ContinueOnError)
		audit := fs.String("audit", "", "audit jsonl path (default <hub>/var/log/mcp-audit.jsonl)")
		noAudit := fs.Bool("no-audit", false, "disable the write audit log (discouraged)")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		r, ok := resolve(rootFlag)
		if !ok {
			return 1
		}
		path := ""
		if !*noAudit {
			path = *audit
			if path == "" {
				path = filepath.Join(r.Sys, "var", "log", "mcp-audit.jsonl")
			}
		}
		return mcp.ServeStdio(r, path)
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: mcp %s\n", args[0])
		return 3
	}
}
