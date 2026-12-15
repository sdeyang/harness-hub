// Package cli wires subcommands to the internal packages.
// Exit codes: 0 ok, 1 error (usage/security/IO), 2 doctor blocking,
// 3 NOT_IMPLEMENTED.
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"hub/internal/atomicio"
	"hub/internal/canary"
	"hub/internal/doctor"
	"hub/internal/domain"
	"hub/internal/export"
	"hub/internal/gc"
	"hub/internal/gen"
	"hub/internal/hubinit"
	"hub/internal/integration"
	"hub/internal/kbindex"
	"hub/internal/kbvec"
	"hub/internal/mcp"
	"hub/internal/memseal"
	"hub/internal/project"
	"hub/internal/root"
	"hub/internal/skillpipe"
	"hub/internal/status"
	"hub/internal/version"
)

func errExit(err error) { fmt.Fprintf(os.Stderr, "ERROR: %v\n", err) }

func extractRoot(args []string) (string, []string) {
	var rf string
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--root" && i+1 < len(args):
			rf = args[i+1]
			i++
		case strings.HasPrefix(a, "--root="):
			rf = strings.TrimPrefix(a, "--root=")
		default:
			rest = append(rest, a)
		}
	}
	return rf, rest
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `hub %s — harness-hub manager

usage: hub [--root PATH] <command> [args]

commands:
  init [--dry-run]                              create/validate the three domains
  doctor [--fix] [--json]                       health checks (exit 0=pass 1=warn 2=block)
  project new <name>                            create a managed project
  project list                                  list projects
  project status <name>                         project details
  project adopt <path> [--name n] [--dry-run]   import a repo (non-destructive copy)
  project archive <name> [--json]               package a project into hub/var/archives (non-destructive; originals kept)
  path resolve                                  show resolved roots and source
  path check --kind K --path P                  validate a write target
  write --kind K --path P --from FILE|-         policy-checked atomic write (with backup)
  backup list                                   list backups
  backup restore --from B --to KIND:PATH        restore a backup through the policy
  integration list                              list pinned components from manifest.lock.toml
  integration verify                            cache-vs-pin consistency (commit/tree/worktree)
  integration plan <id>                         dry-run activation plan (JSON; executes nothing)
  knowledge index [--rebuild] [--json]          rebuild FTS5 index over shared/knowledge + hub/docs (derived)
  knowledge search <query> [--json] [--limit N] [--domain knowledge|docs|all]
                                                offline phrase search (path + domain + snippet)
  knowledge embed [--json] [--limit N] [--rebuild]
                                                chunk KB docs and embed via the local :8912 endpoint into new kb_vec tables (separate derived DB; files/docs untouched; endpoint down -> rc=1)
  reindex [--json] [--domain knowledge|docs|all]
                                                explicit KB index rebuild (knowledge index --rebuild; --domain clears+rebuilds one domain)
  search <query> [--json] [--limit N] [--domain knowledge|docs|all] [--mode auto|fts|vector]
                                                search facade: FTS5 first, vector fallback when FTS5 is empty/thin; every hit carries retrieval_mode + score
  memory list [--json]                          list shared/memory entries with sha256
  memory seal [--verify] [--json]               seal/verify shared/memory integrity hashes (record in hub/var; read-only on shared/)
  skills list [--json] [--scope M/H/A] [--duplicates]
                                                list SSOT skills in the three-level tree shared/agents/<machine>/<harness>/<agent>/skills (plus legacy shared/skills); --duplicates reports names present in >1 scope (report-only)
  skills import --from DIR [--into M/H/A] [--dry-run] [--json]
                                                promote skill folders into a tree scope through the collision gate (skills-cli engine output enters only via this gate); --into defaults to machine.toml hostname + hermes/default
  skills adopt --from M/H/A/NAME [--into M/H/A] [--check] [--dry-run] [--json]
                                                copy one skill (NAME may be a category path like creative/foo) from another agent's scope into a target scope (source never moved/deleted; collision gate: identical=SKIP, different=REJECT; provenance record in .adopt.json; --check = read-only staleness report vs source)
  skills verify [--json]                        sanity-check SSOT skills in tree + legacy root (SKILL.md present and non-empty; read-only)
  canary --self-test | --transcript FILE [--json]
                                                superpowers bootstrap canary (C1–C5 assertions; self-test uses bundled fixtures)
  machine status [--json]                       machine-id, domains, repo heads, generation
  status [--json]                               aggregate summary: identity, repos+porcelain, generation, index, doctor exit (rc 0=healthy incl. doctor rc=1 steady state, 1=unhealthy/root failure)
  audit [--json] [--tool T] [--limit N]         read-only rollup of hub/var/log/mcp-audit.jsonl (missing file -> empty summary, rc=0)
  gc [--json] [--dry-run]                       aggregate janitor: sweeps hub-owned .tmp-*/.hub-tmp-* orphans under hub/var/tmp; CAS blobs, staging generations, releases and backups are reported only, never deleted (rc 0=report ok, 1=root/IO failure)
  export [--json] [--out DIR] [--skip-tests]    build the delivery package (README/MANIFEST/SHA256SUMS/source tarball/docs/acceptance-logs/test-results) and self-verify it; --out must be absolute and never inside shared/
  session append --harness H [--kind K] [--payload JSON|-]
                                                append one event to this device's open shard
  session seal --harness H                      seal (make immutable) the open shard
  session list [--harness H] [--json]           list shards per device
  session inbox [--json]                        sealed shards from peers, not yet ingested
  session import --from DIR [--json]            ingest peer shards; dedupe by event_id (idempotent)
  cas put --from FILE [--name N] [--expect-sha S]
                                                content-addressed store (hash mismatch -> reject)
  cas get --name N | --sha S [--out FILE]       missing blob -> SYNC_PENDING (exit 4), never repaired
  cas verify [--json]                           recompute every blob hash
  cas status [--json]                           blobs/bytes/refs + pending refs
  cas gc [--json]                               report unreferenced blobs; never deletes
  bundle create --repo R [--json]               git bundle -> shared/artifacts/git-bundles
  bundle verify --bundle B [--repo R] [--json]  structure + prerequisite check
  bundle import --bundle B --repo R [--merge]   fetch (and fast-forward merge); PENDING -> IMPORTED
  bundle list [--json]                          bundles with PENDING/IMPORTED state
  conflict record --path P [--json]             record this machine's hash for a mutable doc
  conflict scan [--json]                        three-way base-hash compare; exit 1 on CONFLICT
  conflict find [--json]                        list *.sync-conflict-* files (detect only)
  conflict backup [--json]                      copy them to hub/var/backup; originals kept
  sync boundaries [--json]                      what may / must never travel by file sync
  sync template [--out FILE]                    suggested .hub-syncignore (never writes .stignore)
  update check [--json] [--offline]             compare pins vs upstream latest releases
  update plan <id> [--json] [--offline]         candidate generation plan + approval flags
  update stage <id> [--json]                    build isolated staging generation
  update apply <id> [--json] [--dry-run]        15-step transaction (dry-run without approval)
  update status [--json]                        current/generations/releases/history summary
  update history [--json]                       update transaction history
  update rollback [--to GEN] [--json]           restore previous generation (preserves user data)
  self update [--json] [--offline]              check+stage all managed integrations (no activation)
  mcp serve [--audit PATH] [--no-audit]         stdio JSON-RPC MCP server (shared-domain tools)
  internal atomic-write --target T --size N [--chunk-delay ms] [--kill-after N] [--fail-verify]
  internal sweep --dir D

write kinds: %s

exit codes: 0 ok, 1 error (usage/security/IO/conflict), 2 doctor blocking,
3 NOT_IMPLEMENTED, 4 SYNC_PENDING (reference valid, blob not arrived)
`, version.Version, strings.Join(domain.Kinds(), " "))
}

// Run is the CLI entry point; it returns the process exit code.
func Run(args []string) int {
	rootFlag, rest := extractRoot(args)
	if len(rest) == 0 {
		usage(os.Stderr)
		return 1
	}
	switch rest[0] {
	case "help", "-h", "--help":
		usage(os.Stdout)
		return 0
	case "version":
		fmt.Println(version.Version)
		return 0
	case "init":
		return cmdInit(rootFlag, rest[1:])
	case "doctor":
		return cmdDoctor(rootFlag, rest[1:])
	case "project":
		return cmdProject(rootFlag, rest[1:])
	case "path":
		return cmdPath(rootFlag, rest[1:])
	case "write":
		return cmdWrite(rootFlag, rest[1:])
	case "backup":
		return cmdBackup(rootFlag, rest[1:])
	case "integration":
		return cmdIntegration(rootFlag, rest[1:])
	case "knowledge":
		return cmdKnowledge(rootFlag, rest[1:])
	case "reindex":
		return cmdReindex(rootFlag, rest[1:])
	case "search":
		return cmdSearch(rootFlag, rest[1:])
	case "memory":
		return cmdMemory(rootFlag, rest[1:])
	case "skills":
		return cmdSkills(rootFlag, rest[1:])
	case "canary":
		return cmdCanary(rootFlag, rest[1:])
	case "internal":
		return cmdInternal(rootFlag, rest[1:])
	case "machine":
		return cmdMachine(rootFlag, rest[1:])
	case "status":
		return cmdStatus(rootFlag, rest[1:])
	case "audit":
		return cmdAudit(rootFlag, rest[1:])
	case "gc":
		return cmdGC(rootFlag, rest[1:])
	case "export":
		return cmdExport(rootFlag, rest[1:])
	case "session":
		return cmdSession(rootFlag, rest[1:])
	case "cas":
		return cmdCAS(rootFlag, rest[1:])
	case "bundle":
		return cmdBundle(rootFlag, rest[1:])
	case "conflict":
		return cmdConflict(rootFlag, rest[1:])
	case "sync":
		return cmdSync(rootFlag, rest[1:])
	case "update":
		return cmdUpdate(rootFlag, rest[1:])
	case "self":
		return cmdSelf(rootFlag, rest[1:])
	case "mcp":
		return cmdMCP(rootFlag, rest[1:])
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: %s (planned in a later phase; see hub/docs/STATE.md)\n", rest[0])
		return 3
	}
}

func resolve(rootFlag string) (*root.Roots, bool) {
	r, err := root.ResolveRoot(rootFlag)
	if err != nil {
		errExit(err)
		return nil, false
	}
	return r, true
}

func cmdInit(rootFlag string, args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "report intended actions without changing anything")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	if err := hubinit.Run(r, os.Stdout, *dry); err != nil {
		errExit(err)
		return 1
	}
	return 0
}

func cmdDoctor(rootFlag string, args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fix := fs.Bool("fix", false, "repair what is safely repairable")
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	return doctor.Run(r, *fix, *jsonOut, os.Stdout)
}

// splitFlags separates Go flags (which must precede positionals) from
// positional args so `adopt <path> --name n` and `adopt --name n <path>`
// both work.
func splitFlags(args []string, valueFlags map[string]bool) (positional, flagArgs []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") {
			name := strings.TrimPrefix(a, "--")
			if strings.Contains(name, "=") {
				flagArgs = append(flagArgs, a)
				continue
			}
			if valueFlags[name] {
				flagArgs = append(flagArgs, a)
				if i+1 < len(args) {
					i++
					flagArgs = append(flagArgs, args[i])
				}
				continue
			}
			flagArgs = append(flagArgs, a)
			continue
		}
		positional = append(positional, a)
	}
	return
}

func cmdProject(rootFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hub project new|list|status|adopt|archive ...")
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "new":
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "usage: hub project new <name>")
			return 1
		}
		if err := project.New(r, args[1], os.Stdout); err != nil {
			errExit(err)
			return 1
		}
		return 0
	case "list":
		list, err := project.List(r)
		if err != nil {
			errExit(err)
			return 1
		}
		for _, info := range list {
			git := "no-repo"
			if info.Repo {
				git = info.Branch + "@" + info.Head + " dirty=" + fmt.Sprint(info.Dirty)
			}
			fmt.Printf("%-16s %-10s %s\n", info.Name, git, info.Path)
		}
		return 0
	case "status":
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "usage: hub project status <name>")
			return 1
		}
		if err := project.Status(r, args[1], os.Stdout); err != nil {
			errExit(err)
			return 1
		}
		return 0
	case "adopt":
		pos, fl := splitFlags(args[1:], map[string]bool{"name": true})
		fs := flag.NewFlagSet("adopt", flag.ContinueOnError)
		name := fs.String("name", "", "target project name (default: source basename)")
		dry := fs.Bool("dry-run", false, "show plan without copying")
		if err := fs.Parse(fl); err != nil {
			return 1
		}
		if len(pos) != 1 {
			fmt.Fprintln(os.Stderr, "usage: hub project adopt <path> [--name n] [--dry-run]")
			return 1
		}
		if err := project.Adopt(r, pos[0], *name, *dry, os.Stdout); err != nil {
			errExit(err)
			return 1
		}
		return 0
	case "archive":
		// Go flag stops at positional args: pre-extract flags (STATE pitfall).
		pos, fl := splitFlags(args[1:], map[string]bool{"json": true})
		fs := flag.NewFlagSet("archive", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(fl); err != nil {
			return 1
		}
		if len(pos) != 1 {
			fmt.Fprintln(os.Stderr, "usage: hub project archive <name> [--json]")
			return 1
		}
		w := io.Writer(os.Stdout)
		if *jsonOut {
			w = io.Discard // JSON envelope carries the record; suppress the human line
		}
		res, err := project.Archive(r, pos[0], w)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(res)
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: project %s\n", args[0])
		return 3
	}
}

func joinTarget(r *root.Roots, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(r.Root, filepath.Clean(p))
}

func cmdPath(rootFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hub path resolve | path check --kind K --path P")
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "resolve":
		fmt.Printf("root=%s\nsource=%s\nsys=%s\nshared=%s\nprojects=%s\n",
			r.Root, r.Source, r.Sys, r.Shared, r.Projects)
		return 0
	case "check":
		fs := flag.NewFlagSet("check", flag.ContinueOnError)
		kind := fs.String("kind", "", "write kind")
		path := fs.String("path", "", "target path (relative to HUB_ROOT or absolute)")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		k, ok := domain.ParseKind(*kind)
		if !ok {
			fmt.Fprintf(os.Stderr, "REJECT: unknown kind %q (kinds: %s)\n", *kind, strings.Join(domain.Kinds(), " "))
			return 1
		}
		abs, dr, err := domain.CheckWritePath(r, k, joinTarget(r, *path))
		if err != nil {
			fmt.Fprintf(os.Stderr, "REJECT: %v\n", err)
			return 1
		}
		fmt.Printf("OK kind=%s target=%s domain=%s\n", k, abs, dr)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: path %s\n", args[0])
		return 3
	}
}

func cmdWrite(rootFlag string, args []string) int {
	fs := flag.NewFlagSet("write", flag.ContinueOnError)
	kind := fs.String("kind", "", "write kind")
	path := fs.String("path", "", "target path (relative to HUB_ROOT or absolute)")
	from := fs.String("from", "", "source file, or - for stdin")
	dry := fs.Bool("dry-run", false, "validate only, do not write")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	k, ok := domain.ParseKind(*kind)
	if !ok {
		fmt.Fprintf(os.Stderr, "REJECT: unknown kind %q (kinds: %s)\n", *kind, strings.Join(domain.Kinds(), " "))
		return 1
	}
	r, ok2 := resolve(rootFlag)
	if !ok2 {
		return 1
	}
	abs, _, err := domain.CheckWritePath(r, k, joinTarget(r, *path))
	if err != nil {
		fmt.Fprintf(os.Stderr, "REJECT: %v\n", err)
		return 1
	}
	var content []byte
	if *from == "-" {
		content, err = io.ReadAll(os.Stdin)
	} else if *from != "" {
		content, err = os.ReadFile(*from)
	} else {
		fmt.Fprintln(os.Stderr, "write: --from FILE or --from - required")
		return 1
	}
	if err != nil {
		errExit(err)
		return 1
	}
	rel, _ := filepath.Rel(r.Root, abs)
	if err := atomicio.Write(abs, content, atomicio.Options{
		DryRun:    *dry,
		BackupDir: filepath.Join(r.Sys, "var", "backup"),
		BackupRel: rel,
	}); err != nil {
		errExit(err)
		return 1
	}
	if !*dry {
		fmt.Printf("WROTE %s (%d bytes, backup enabled)\n", abs, len(content))
	}
	return 0
}

func cmdBackup(rootFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hub backup list | hub backup restore --from B --to KIND:PATH")
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	bdir := filepath.Join(r.Sys, "var", "backup")
	switch args[0] {
	case "list":
		list, err := atomicio.ListBackups(bdir)
		if err != nil {
			errExit(err)
			return 1
		}
		for _, l := range list {
			fmt.Println(filepath.Join(bdir, l))
		}
		return 0
	case "restore":
		fs := flag.NewFlagSet("restore", flag.ContinueOnError)
		from := fs.String("from", "", "backup file path")
		to := fs.String("to", "", "target as KIND:PATH")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *from == "" || *to == "" {
			fmt.Fprintln(os.Stderr, "restore: --from and --to KIND:PATH required")
			return 1
		}
		i := strings.Index(*to, ":")
		if i < 0 {
			fmt.Fprintln(os.Stderr, "restore: --to must be KIND:PATH")
			return 1
		}
		k, ok := domain.ParseKind((*to)[:i])
		if !ok {
			fmt.Fprintf(os.Stderr, "REJECT: unknown kind in --to\n")
			return 1
		}
		content, err := os.ReadFile(*from)
		if err != nil {
			errExit(err)
			return 1
		}
		abs, _, err := domain.CheckWritePath(r, k, joinTarget(r, (*to)[i+1:]))
		if err != nil {
			fmt.Fprintf(os.Stderr, "REJECT: %v\n", err)
			return 1
		}
		rel, _ := filepath.Rel(r.Root, abs)
		if err := atomicio.Write(abs, content, atomicio.Options{
			BackupDir: bdir,
			BackupRel: rel,
		}); err != nil {
			errExit(err)
			return 1
		}
		fmt.Printf("RESTORED %s from %s\n", abs, *from)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: backup %s\n", args[0])
		return 3
	}
}

func cmdIntegration(rootFlag string, args []string) int {
	if len(args) == 0 {
		// P1 invariant: bare command stays NOT_IMPLEMENTED (gate assertion).
		fmt.Fprintln(os.Stderr, "NOT_IMPLEMENTED: hub integration (subcommands implemented so far: list, verify, plan, stage, apply, activate, deactivate)")
		return 3
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "list":
		if err := integration.List(r, os.Stdout); err != nil {
			errExit(err)
			return 1
		}
		return 0
	case "verify":
		return integration.Verify(r, os.Stdout)
	case "plan":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: hub integration plan <component-id>")
			return 1
		}
		return integration.Plan(r, args[1], os.Stdout)
	case "stage":
		// Delegates to the update transaction machinery (same as `update stage`).
		return updateStage(rootFlag, args[1:])
	case "apply":
		// Delegates to the update transaction machinery (same as `update apply`).
		return updateApply(rootFlag, args[1:])
	case "activate":
		// Activation transaction: the approval-gated update.Apply 15-step
		// transaction (same code path as `update apply`). Without an approval
		// marker this renders a dry-run (zero writes, current untouched).
		return updateApply(rootFlag, args[1:])
	case "deactivate":
		return integrationDeactivate(rootFlag, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: integration %s\n", args[0])
		return 3
	}
}

// integrationDeactivate removes the current generation pointer, deactivating
// the active integration. Releases/staging are left intact (non-destructive).
func integrationDeactivate(rootFlag string, args []string) int {
	jsonOut, _, _, _, _ := extractFlags(args)
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	l := gen.ForSys(r.Sys)
	if _, had := l.ReadCurrent(); !had {
		fmt.Fprintln(os.Stderr, "deactivate: no active generation (current ABSENT)")
		return 1
	}
	if err := l.Deactivate(); err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(map[string]any{"deactivated": true, "current": "absent"})
	} else {
		fmt.Println("current: REMOVED (integration deactivated; releases intact)")
	}
	return 0
}

func cmdKnowledge(rootFlag string, args []string) int {
	if len(args) == 0 {
		// P1 invariant: bare command stays NOT_IMPLEMENTED (gate assertion).
		fmt.Fprintln(os.Stderr, "NOT_IMPLEMENTED: hub knowledge (subcommands implemented so far: index, search, embed)")
		return 3
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "index":
		fs := flag.NewFlagSet("knowledge index", flag.ContinueOnError)
		rebuild := fs.Bool("rebuild", false, "drop and recreate the index from scratch")
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		st, err := kbindex.Index(r, *rebuild)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(st)
			return 0
		}
		fmt.Printf("index: added=%d updated=%d deleted=%d skipped=%d total=%d db=%s\n",
			st.Added, st.Updated, st.Deleted, st.Skipped, st.Total, st.DB)
		return 0
	case "search":
		// Flags may follow the positional query (contract: search <query> [--json]);
		// Go's flag package stops at the first positional, so pre-extract them.
		jsonOut := false
		limit := 20
		domain := kbindex.DomainAll
		var pos []string
		rest := args[1:]
		for i := 0; i < len(rest); i++ {
			switch {
			case rest[i] == "--json":
				jsonOut = true
			case rest[i] == "--limit" && i+1 < len(rest):
				n, err := strconv.Atoi(rest[i+1])
				if err != nil {
					fmt.Fprintf(os.Stderr, "invalid --limit %q\n", rest[i+1])
					return 1
				}
				limit = n
				i++
			case strings.HasPrefix(rest[i], "--limit="):
				n, err := strconv.Atoi(strings.TrimPrefix(rest[i], "--limit="))
				if err != nil {
					fmt.Fprintf(os.Stderr, "invalid --limit %q\n", rest[i])
					return 1
				}
				limit = n
			case rest[i] == "--domain" && i+1 < len(rest):
				domain = rest[i+1]
				i++
			case strings.HasPrefix(rest[i], "--domain="):
				domain = strings.TrimPrefix(rest[i], "--domain=")
			default:
				pos = append(pos, rest[i])
			}
		}
		q := strings.Join(pos, " ")
		if q == "" {
			fmt.Fprintln(os.Stderr, "usage: hub knowledge search <query> [--json] [--limit N] [--domain knowledge|docs|all]")
			return 1
		}
		switch domain {
		case kbindex.DomainAll, kbindex.DomainKnowledge, kbindex.DomainDocs:
		default:
			fmt.Fprintf(os.Stderr, "invalid --domain %q (want knowledge|docs|all)\n", domain)
			return 1
		}
		hits, err := kbindex.Search(r, q, limit, domain)
		if err != nil {
			errExit(err)
			return 1
		}
		if jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(hits)
			return 0
		}
		for _, h := range hits {
			fmt.Printf("%s  [%s]  %s\n", h.Path, h.Domain, h.Snippet)
		}
		fmt.Printf("hits=%d\n", len(hits))
		return 0
	case "embed":
		// F6 semantic entry: chunk KB docs, embed via the local endpoint into
		// the separate kb_vec store. Endpoint failure -> rc=1 (never silent).
		fs := flag.NewFlagSet("knowledge embed", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		limit := fs.Int("limit", 0, "max documents to embed (0 = all)")
		rebuild := fs.Bool("rebuild", false, "clear existing vectors first (deletion count reported)")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		res, err := kbvec.Embed(r, kbvec.Options{Endpoint: kbvec.DefaultEndpoint, Limit: *limit, Rebuild: *rebuild})
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(res)
			return 0
		}
		fmt.Printf("embed: docs=%d chunks=%d embedded=%d skipped=%d deleted=%d dims=%d db=%s\n",
			res.Docs, res.Chunks, res.Embedded, res.Skipped, res.Deleted, res.Dims, res.DB)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: knowledge %s\n", args[0])
		return 3
	}
}

// cmdReindex is the F6 explicit KB index rebuild: a thin top-level alias for
// `knowledge index --rebuild`. --domain D clears that domain's rows and
// rebuilds only it (the other domain is untouched); default/all = full rebuild.
// rc: 0 = success, 1 = failure.
func cmdReindex(rootFlag string, args []string) int {
	fs := flag.NewFlagSet("reindex", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "machine-readable output")
	domain := fs.String("domain", "", "rebuild only this domain (knowledge|docs|all; default: all)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	switch *domain {
	case "", kbindex.DomainAll, kbindex.DomainKnowledge, kbindex.DomainDocs:
	default:
		fmt.Fprintf(os.Stderr, "invalid --domain %q (want knowledge|docs|all)\n", *domain)
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	dom := *domain
	if dom == "" {
		dom = kbindex.DomainAll
	}
	cleared := 0
	var st *kbindex.Stats
	var err error
	if dom == kbindex.DomainKnowledge || dom == kbindex.DomainDocs {
		if cleared, err = kbindex.ClearDomain(r, dom); err != nil {
			errExit(err)
			return 1
		}
		st, err = kbindex.Index(r, false)
	} else {
		st, err = kbindex.Index(r, true)
	}
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		out := struct {
			Domain  string `json:"domain"`
			Cleared int    `json:"cleared"`
			*kbindex.Stats
		}{dom, cleared, st}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(out)
		return 0
	}
	fmt.Printf("reindex: domain=%s cleared=%d added=%d updated=%d deleted=%d skipped=%d total=%d db=%s\n",
		dom, cleared, st.Added, st.Updated, st.Deleted, st.Skipped, st.Total, st.DB)
	return 0
}

// searchOutput is the F6 facade JSON envelope.
type searchOutput struct {
	Query         string         `json:"query"`
	Mode          string         `json:"mode"`
	Domain        string         `json:"domain"`
	RetrievalMode string         `json:"retrieval_mode"` // overall: fts|vector|hybrid|none
	FTSHits       int            `json:"fts_hits"`
	VectorHits    int            `json:"vector_hits"`
	Results       []kbvec.Result `json:"results"`
}

// cmdSearch is the F6 search facade: FTS5 first, vector fallback when FTS5
// is empty/thin (auto). Every hit carries retrieval_mode + score. FTS5
// results are always preserved; a vector failure never fails the command in
// auto mode (warning on stderr, rc stays 0). Explicit --mode vector demands
// vectors: endpoint/store failure -> rc=1.
func cmdSearch(rootFlag string, args []string) int {
	jsonOut := false
	limit := 20
	domain := kbindex.DomainAll
	mode := "auto"
	var pos []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--limit" && i+1 < len(args):
			n, err := strconv.Atoi(args[i+1])
			if err != nil {
				fmt.Fprintf(os.Stderr, "invalid --limit %q\n", args[i+1])
				return 1
			}
			limit = n
			i++
		case strings.HasPrefix(args[i], "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--limit="))
			if err != nil {
				fmt.Fprintf(os.Stderr, "invalid --limit %q\n", args[i])
				return 1
			}
			limit = n
		case args[i] == "--domain" && i+1 < len(args):
			domain = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--domain="):
			domain = strings.TrimPrefix(args[i], "--domain=")
		case args[i] == "--mode" && i+1 < len(args):
			mode = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--mode="):
			mode = strings.TrimPrefix(args[i], "--mode=")
		default:
			pos = append(pos, args[i])
		}
	}
	q := strings.Join(pos, " ")
	if q == "" {
		fmt.Fprintln(os.Stderr, "usage: hub search <query> [--json] [--limit N] [--domain knowledge|docs|all] [--mode auto|fts|vector]")
		return 1
	}
	switch domain {
	case kbindex.DomainAll, kbindex.DomainKnowledge, kbindex.DomainDocs:
	default:
		fmt.Fprintf(os.Stderr, "invalid --domain %q (want knowledge|docs|all)\n", domain)
		return 1
	}
	switch mode {
	case "auto", "fts", "vector":
	default:
		fmt.Fprintf(os.Stderr, "invalid --mode %q (want auto|fts|vector)\n", mode)
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	var ftsHits []kbindex.Hit
	var vecHits []kbvec.Hit
	if mode != "vector" {
		var err error
		ftsHits, err = kbindex.Search(r, q, limit, domain)
		if err != nil {
			errExit(err)
			return 1
		}
	}
	if mode != "fts" {
		var err error
		vecHits, err = kbvec.Search(r, q, limit, domain, kbvec.DefaultEndpoint)
		if err != nil {
			if mode == "vector" {
				errExit(err)
				return 1
			}
			// auto: vector is best-effort; FTS5 results stand alone
			fmt.Fprintf(os.Stderr, "WARNING: vector fallback unavailable: %v\n", err)
		}
	}
	results := kbvec.Merge(mode, ftsHits, vecHits, limit)
	overall := "none"
	hasFts, hasVec := false, false
	for _, res := range results {
		if res.RetrievalMode == "fts" {
			hasFts = true
		} else {
			hasVec = true
		}
	}
	if hasFts && hasVec {
		overall = "hybrid"
	} else if hasFts {
		overall = "fts"
	} else if hasVec {
		overall = "vector"
	}
	out := searchOutput{Query: q, Mode: mode, Domain: domain, RetrievalMode: overall,
		FTSHits: len(ftsHits), VectorHits: len(vecHits), Results: results}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(out)
		return 0
	}
	for _, res := range results {
		fmt.Printf("%s  [%s]  (%s score=%.4f)  %s\n", res.Path, res.Domain, res.RetrievalMode, res.Score, res.Snippet)
	}
	fmt.Printf("hits=%d retrieval=%s fts=%d vector=%d\n", len(results), overall, out.FTSHits, out.VectorHits)
	return 0
}

func cmdMemory(rootFlag string, args []string) int {
	if len(args) == 0 {
		// P1 invariant: bare command stays NOT_IMPLEMENTED (gate assertion).
		fmt.Fprintln(os.Stderr, "NOT_IMPLEMENTED: hub memory (subcommands implemented so far: list)")
		return 3
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("memory list", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		ents, err := kbindex.ListMemory(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(ents)
			return 0
		}
		for _, e := range ents {
			fmt.Printf("%-40s %s %d\n", e.Path, e.SHA256, e.Size)
		}
		fmt.Printf("entries=%d\n", len(ents))
		return 0
	case "seal":
		fs := flag.NewFlagSet("memory seal", flag.ContinueOnError)
		verify := fs.Bool("verify", false, "recompute and compare against the seal record")
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *verify {
			rec, drift, err := memseal.Verify(r)
			if err != nil {
				errExit(err)
				return 1
			}
			if *jsonOut {
				out := map[string]any{"sealed_at": rec.SealedAt, "count": rec.Count, "root_digest": rec.RootDigest, "drift": drift, "clean": len(drift) == 0}
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				enc.Encode(out)
				if len(drift) > 0 {
					return 1
				}
				return 0
			}
			if len(drift) == 0 {
				fmt.Printf("MEMORY_SEAL_CLEAN sealed_at=%s count=%d root_digest=%s\n", rec.SealedAt, rec.Count, rec.RootDigest)
				return 0
			}
			for _, d := range drift {
				fmt.Fprintln(os.Stderr, "DRIFT "+d)
			}
			fmt.Fprintf(os.Stderr, "MEMORY_SEAL_DRIFT %d\n", len(drift))
			return 1
		}
		rec, err := memseal.Seal(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(rec)
			return 0
		}
		fmt.Printf("MEMORY_SEAL_OK entries=%d root_digest=%s -> %s\n", rec.Count, rec.RootDigest, memseal.SealPath(r))
		return 0
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: memory %s\n", args[0])
		return 3
	}
}

// cmdSkills is the F7 skills-cli integration: the pinned vercel-labs/skills
// CLI is only an import/lock/restore ENGINE (manifest adapter_api); promotion
// into the SSOT three-level tree shared/agents/<machine>/<harness>/<agent>/
// skills goes through the skillpipe collision gate, which this command
// exposes as a top-level family. S3 scoped the gate per agent subtree.
func cmdSkills(rootFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hub skills list|import|adopt|verify ...")
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("skills list", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		scopeF := fs.String("scope", "", "only this <machine>/<harness>/<agent> scope")
		dups := fs.Bool("duplicates", false, "report skill names present in more than one scope")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *dups {
			groups, err := skillpipe.Duplicates(r)
			if err != nil {
				errExit(err)
				return 1
			}
			if *jsonOut {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				enc.Encode(map[string]any{"duplicates": groups, "count": len(groups)})
				return 0
			}
			for _, g := range groups {
				fmt.Printf("DUP %s in %s\n", g.Name, strings.Join(g.Scopes, " "))
			}
			fmt.Printf("duplicates=%d\n", len(groups))
			return 0
		}
		infos, err := skillpipe.List(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if *scopeF != "" {
			filtered := []skillpipe.SkillInfo{}
			for _, s := range infos {
				if s.Scope == *scopeF {
					filtered = append(filtered, s)
				}
			}
			infos = filtered
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(infos)
			return 0
		}
		for _, s := range infos {
			fmt.Printf("%-32s %-28s files=%-4d bytes=%-8d SKILL.md=%s\n", s.Scope, s.Name, s.Files, s.Bytes, s.SkillMDSha256)
		}
		fmt.Printf("skills=%d\n", len(infos))
		return 0
	case "import":
		fs := flag.NewFlagSet("skills import", flag.ContinueOnError)
		from := fs.String("from", "", "staging directory containing skill folders (skills-cli engine output)")
		into := fs.String("into", "", "target scope <machine>/<harness>/<agent> (default: machine.toml hostname + hermes/default)")
		dry := fs.Bool("dry-run", false, "collision check only, write nothing")
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *from == "" {
			fmt.Fprintln(os.Stderr, "skills import: --from required")
			return 1
		}
		w := io.Writer(os.Stdout)
		if *jsonOut {
			w = io.Discard
		}
		if err := skillpipe.Import(r, *from, *into, *dry, w); err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			infos, err := skillpipe.List(r)
			if err != nil {
				errExit(err)
				return 1
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(map[string]any{"dry_run": *dry, "skills": infos})
		}
		return 0
	case "adopt":
		fs := flag.NewFlagSet("skills adopt", flag.ContinueOnError)
		from := fs.String("from", "", "source <machine>/<harness>/<agent>/<skill-name>; the name may be a category path (creative/foo) (required; not guessed)")
		intoScope := fs.String("into", "", "target scope <machine>/<harness>/<agent> (required)")
		check := fs.Bool("check", false, "read-only staleness check of .adopt.json records (ignore --from/--into)")
		dry := fs.Bool("dry-run", false, "report only, write nothing")
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		sha8 := func(s string) string {
			if len(s) > 8 {
				return s[:8]
			}
			return s
		}
		if *check {
			lines, err := skillpipe.AdoptCheck(r)
			if err != nil {
				errExit(err)
				return 1
			}
			stale, missing := 0, 0
			for _, l := range lines {
				switch l.Status {
				case "STALE":
					stale++
				case "MISSING":
					missing++
				}
			}
			if *jsonOut {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				enc.Encode(map[string]any{"lines": lines, "adopt": len(lines), "stale": stale, "missing": missing})
				return 0
			}
			for _, l := range lines {
				switch l.Status {
				case "STALE":
					fmt.Printf("STALE %s %s recorded=%s now=%s\n", l.Name, l.FromScope, sha8(l.Recorded), sha8(l.Now))
				case "MISSING":
					fmt.Printf("MISSING %s %s\n", l.Name, l.FromScope)
				default:
					fmt.Printf("CURRENT %s\n", l.Name)
				}
			}
			fmt.Printf("adopt=%d stale=%d missing=%d\n", len(lines), stale, missing)
			return 0
		}
		if *from == "" || *intoScope == "" {
			fmt.Fprintln(os.Stderr, "skills adopt: --from <machine>/<harness>/<agent>/<skill> and --into <machine>/<harness>/<agent> are required (use --check for the staleness report)")
			return 1
		}
		segs := strings.Split(*from, "/")
		if len(segs) < 4 {
			fmt.Fprintf(os.Stderr, "skills adopt: --from must be <machine>/<harness>/<agent>/<skill>, got %q\n", *from)
			return 1
		}
		fromScope := strings.Join(segs[:3], "/")
		fromName := strings.Join(segs[3:], "/")
		w := io.Writer(os.Stdout)
		if *jsonOut {
			w = io.Discard
		}
		res, err := skillpipe.Adopt(r, fromScope, fromName, *intoScope, *dry, w)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(res)
		}
		return 0
	case "verify":
		fs := flag.NewFlagSet("skills verify", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		problems, err := skillpipe.Verify(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(map[string]any{"problems": problems, "clean": len(problems) == 0})
			if len(problems) > 0 {
				return 1
			}
			return 0
		}
		if len(problems) == 0 {
			fmt.Println("SKILLS_VERIFY_OK")
			return 0
		}
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "PROBLEM "+p)
		}
		fmt.Fprintf(os.Stderr, "SKILLS_VERIFY_FAIL %d\n", len(problems))
		return 1
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: skills %s\n", args[0])
		return 3
	}
}

// cmdCanary runs the Superpowers bootstrap canary (C1–C5, P4 contract).
func cmdCanary(rootFlag string, args []string) int {
	fs := flag.NewFlagSet("canary", flag.ContinueOnError)
	selfTest := fs.Bool("self-test", false, "run the assertion engine against bundled fixtures")
	transcript := fs.String("transcript", "", "evaluate a real session transcript (JSON)")
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if !*selfTest && *transcript == "" {
		fmt.Fprintln(os.Stderr, "usage: hub canary --self-test | --transcript FILE [--json]")
		return 1
	}
	if *selfTest && *transcript != "" {
		fmt.Fprintln(os.Stderr, "canary: --self-test and --transcript are mutually exclusive")
		return 1
	}
	if *selfTest {
		w := io.Writer(os.Stdout)
		if *jsonOut {
			w = io.Discard
		}
		if err := canary.SelfTest(w); err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			fmt.Println(`{"self_test":"PASS"}`)
		}
		return 0
	}
	data, err := os.ReadFile(*transcript)
	if err != nil {
		errExit(err)
		return 1
	}
	doc, err := canary.ParseTranscript(data)
	if err != nil {
		errExit(fmt.Errorf("transcript parse error: %w", err))
		return 1
	}
	results := canary.Evaluate(doc)
	w := io.Writer(os.Stdout)
	if *jsonOut {
		w = io.Discard
	}
	failed := canary.Report(results, w)
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(map[string]any{"transcript": *transcript, "results": results, "failed": failed})
	}
	if failed > 0 {
		return 1
	}
	return 0
}

// cmdStatus renders the F4 aggregate summary. rc contract: 0 = healthy
// (doctor rc=1 WARN steady state is healthy and reported as doctor_exit),
// 1 = root resolution failure, machine identity failure, or unhealthy.
func cmdStatus(rootFlag string, args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	s, err := status.Collect(r)
	if err != nil {
		errExit(err)
		return 1
	}
	if err := status.Write(os.Stdout, s, *jsonOut); err != nil {
		errExit(err)
		return 1
	}
	if !s.Healthy {
		return 1
	}
	return 0
}

// cmdAudit rolls up the MCP audit log read-only (F4). Flags may appear in
// any order — same pre-extraction contract as `knowledge search`, so the
// Go flag package never trips on positional ordering. A missing audit file
// yields an empty summary with rc=0: the log is optional runtime state.
func cmdAudit(rootFlag string, args []string) int {
	jsonOut := false
	tool := ""
	limit := 10
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--tool" && i+1 < len(args):
			tool = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--tool="):
			tool = strings.TrimPrefix(args[i], "--tool=")
		case args[i] == "--limit" && i+1 < len(args):
			n, err := strconv.Atoi(args[i+1])
			if err != nil {
				fmt.Fprintf(os.Stderr, "invalid --limit %q\n", args[i+1])
				return 1
			}
			limit = n
			i++
		case strings.HasPrefix(args[i], "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--limit="))
			if err != nil {
				fmt.Fprintf(os.Stderr, "invalid --limit %q\n", args[i])
				return 1
			}
			limit = n
		default:
			fmt.Fprintf(os.Stderr, "audit: unexpected argument %q\n", args[i])
			return 1
		}
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	path := filepath.Join(r.Sys, "var", "log", "mcp-audit.jsonl")
	sum, err := mcp.SummarizeAudit(path, tool, limit)
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(sum); err != nil {
			errExit(err)
			return 1
		}
		return 0
	}
	fmt.Printf("path=%s exists=%v total_lines=%d filtered=%d\n", sum.Path, sum.Exists, sum.TotalLines, sum.Filtered)
	counts := make([]string, 0, len(sum.ByTool))
	for t, n := range sum.ByTool {
		counts = append(counts, fmt.Sprintf("%s=%d", t, n))
	}
	sort.Strings(counts)
	fmt.Printf("by_tool: %s\n", strings.Join(counts, " "))
	for _, rec := range sum.Recent {
		fmt.Printf("%s  %-24s rc=%d args_sha256=%s\n", rec.TS, rec.Tool, rec.RC, rec.ArgsSHA)
	}
	return 0
}

// cmdGC runs the aggregate janitor (F5). rc contract: 0 = report succeeded
// (including "nothing to clean"), 1 = root resolution or IO failure. The only
// real action is sweeping hub/var/tmp orphans; --dry-run reports without
// touching anything.
func cmdGC(rootFlag string, args []string) int {
	fs := flag.NewFlagSet("gc", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "machine-readable output")
	dryRun := fs.Bool("dry-run", false, "report only; do not sweep hub/var/tmp orphans")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	rep, err := gc.Collect(r, !*dryRun)
	if err != nil {
		errExit(err)
		return 1
	}
	if err := gc.Write(os.Stdout, rep, *jsonOut); err != nil {
		errExit(err)
		return 1
	}
	return 0
}

// cmdExport builds and self-verifies the delivery package (F5). Flags may
// appear in any order — same pre-extraction contract as `knowledge search`.
func cmdExport(rootFlag string, args []string) int {
	jsonOut := false
	out := ""
	skipTests := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--skip-tests":
			skipTests = true
		case args[i] == "--out" && i+1 < len(args):
			out = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--out="):
			out = strings.TrimPrefix(args[i], "--out=")
		default:
			fmt.Fprintf(os.Stderr, "export: unexpected argument %q\n", args[i])
			return 1
		}
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	res, err := export.Build(r, export.Options{Out: out, SkipTests: skipTests})
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			errExit(err)
			return 1
		}
		return 0
	}
	fmt.Printf("package=%s version=%s files=%d bytes=%d\n", res.Package, res.Version, res.Files, res.Bytes)
	fmt.Printf("tarball=%s entries=%d bytes=%d\n", res.Tarball, res.TarballEntries, res.TarballBytes)
	fmt.Printf("manifest_rows=%d sums_lines=%d sums_checked=%d sums_ok=%v\n",
		res.ManifestRows, res.SumsLines, res.SumsChecked, res.SumsOK)
	for _, s := range res.SpotChecks {
		fmt.Printf("spot %s bytes=%d match=%v\n", s.Name, s.Bytes, s.Match)
	}
	fmt.Printf("RESULT %s\n", verdictExport(res))
	return 0
}

func verdictExport(res *export.Result) string {
	if res.SumsOK {
		return "PACKAGE_VERIFIED"
	}
	return "PACKAGE_FAILED"
}

func cmdInternal(rootFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hub internal atomic-write ... | internal sweep --dir D")
		return 1
	}
	switch args[0] {
	case "atomic-write":
		fs := flag.NewFlagSet("atomic-write", flag.ContinueOnError)
		target := fs.String("target", "", "target file path")
		size := fs.Int("size", 0, "content size in bytes")
		chunkDelay := fs.Int("chunk-delay", 0, "ms delay between chunks")
		killAfter := fs.Int("kill-after", 0, "SIGKILL self after N bytes written (test hook)")
		failVerify := fs.Bool("fail-verify", false, "force verification failure (test hook)")
		backupDir := fs.String("backup-dir", "", "backup directory (optional)")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *target == "" || *size <= 0 {
			fmt.Fprintln(os.Stderr, "atomic-write: --target and --size required")
			return 1
		}
		content := make([]byte, *size)
		for i := range content {
			content[i] = byte(i % 251)
		}
		opt := atomicio.Options{
			BackupDir:  *backupDir,
			ChunkDelay: time.Duration(*chunkDelay) * time.Millisecond,
			KillAfter:  *killAfter,
			FailVerify: *failVerify,
		}
		if err := atomicio.Write(*target, content, opt); err != nil {
			errExit(err)
			return 1
		}
		fmt.Printf("WROTE %s (%d bytes)\n", *target, *size)
		return 0
	case "sweep":
		fs := flag.NewFlagSet("sweep", flag.ContinueOnError)
		dir := fs.String("dir", "", "directory to sweep for .tmp-* orphans")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *dir == "" {
			fmt.Fprintln(os.Stderr, "sweep: --dir required")
			return 1
		}
		n, err := atomicio.Sweep(*dir)
		if err != nil {
			errExit(err)
			return 1
		}
		fmt.Printf("swept %d orphan(s) in %s\n", n, *dir)
		return 0
	case "current-activate":
		fs := flag.NewFlagSet("current-activate", flag.ContinueOnError)
		target := fs.String("target", "", "generation dir to point current at")
		healthFail := fs.Bool("health-fail", false, "inject a failing health check (test hook)")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *target == "" {
			fmt.Fprintln(os.Stderr, "current-activate: --target required")
			return 1
		}
		r, ok := resolve(rootFlag)
		if !ok {
			return 1
		}
		l := gen.ForSys(r.Sys)
		health := func() error {
			if fi, err := os.Stat(*target); err != nil || !fi.IsDir() {
				return fmt.Errorf("target %s is not a directory", *target)
			}
			if *healthFail {
				return fmt.Errorf("injected health failure")
			}
			return nil
		}
		if err := l.TryActivate(*target, health); err != nil {
			errExit(err)
			return 1
		}
		fmt.Printf("ACTIVATED current -> %s\n", *target)
		return 0
	case "current-show":
		r, ok := resolve(rootFlag)
		if !ok {
			return 1
		}
		l := gen.ForSys(r.Sys)
		if t, had := l.ReadCurrent(); had {
			fmt.Printf("current -> %s\n", t)
		} else {
			fmt.Println("current: ABSENT (no active generation)")
		}
		return 0
	case "current-deactivate":
		r, ok := resolve(rootFlag)
		if !ok {
			return 1
		}
		l := gen.ForSys(r.Sys)
		if err := l.Deactivate(); err != nil {
			errExit(err)
			return 1
		}
		fmt.Println("current: REMOVED")
		return 0
	case "skill-import":
		fs := flag.NewFlagSet("skill-import", flag.ContinueOnError)
		from := fs.String("from", "", "staging directory containing skill folders")
		into := fs.String("into", "", "target scope <machine>/<harness>/<agent> (default: machine.toml hostname + hermes/default)")
		dry := fs.Bool("dry-run", false, "collision check only, write nothing")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *from == "" {
			fmt.Fprintln(os.Stderr, "skill-import: --from required")
			return 1
		}
		r, ok := resolve(rootFlag)
		if !ok {
			return 1
		}
		if err := skillpipe.Import(r, *from, *into, *dry, os.Stdout); err != nil {
			errExit(err)
			return 1
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: internal %s\n", args[0])
		return 3
	}
}
