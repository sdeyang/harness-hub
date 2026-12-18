// P5 command family: machine identity, session shards, CAS blobs, git
// bundles, conflict scanning and the sync boundary contract.
// Bare family commands stay NOT_IMPLEMENTED (rc=3) — the P1/P4 gate
// invariant. Exit code 4 = SYNC_PENDING (reference valid, blob not arrived).
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"hub/internal/bundle"
	"hub/internal/cas"
	"hub/internal/conflict"
	"hub/internal/machine"
	"hub/internal/root"
	"hub/internal/session"
	"hub/internal/synclayer"
)

const exitPending = 4

func cmdMachine(rootFlag string, args []string) int {
	if len(args) == 0 {
		return bareFamilyNI("machine", "status")
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "status":
		fs := flag.NewFlagSet("machine status", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		st, err := machine.Collect(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if err := machine.Write(os.Stdout, st, *jsonOut); err != nil {
			errExit(err)
			return 1
		}
		return 0
	default:
		return subNotImplemented("machine", args[0])
	}
}

func cmdSession(rootFlag string, args []string) int {
	if len(args) == 0 {
		return bareFamilyNI("session", "append", "seal", "list", "inbox", "import")
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "append":
		return runSessionAppend(r, args[1:])

	case "seal":
		return runSessionSeal(r, args[1:])

	case "list":
		return runSessionList(r, args[1:])

	case "inbox":
		return runSessionInbox(r, args[1:])

	case "import":
		return runSessionImport(r, args[1:])

	default:
		return runSessionDefault(r, args)
	}
}

func cmdCAS(rootFlag string, args []string) int {
	if len(args) == 0 {
		return bareFamilyNI("cas", "put", "get", "verify", "status", "gc")
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "put":
		return runCASPut(r, args[1:])

	case "get":
		return runCASGet(r, args[1:])

	case "verify":
		return runCASVerify(r, args[1:])

	case "status":
		return runCASStatus(r, args[1:])

	case "gc":
		return runCASGc(r, args[1:])

	default:
		return runCASDefault(r, args)
	}
}

func cmdBundle(rootFlag string, args []string) int {
	if len(args) == 0 {
		return bareFamilyNI("bundle", "create", "verify", "import", "list")
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "create":
		return runBundleCreate(r, args[1:])

	case "verify":
		return runBundleVerify(r, args[1:])

	case "import":
		return runBundleImport(r, args[1:])

	case "list":
		return runBundleList(r, args[1:])

	default:
		return runBundleDefault(r, args)
	}
}

func cmdConflict(rootFlag string, args []string) int {
	if len(args) == 0 {
		return bareFamilyNI("conflict", "record", "scan", "find", "backup")
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "record":
		fs := flag.NewFlagSet("conflict record", flag.ContinueOnError)
		path := fs.String("path", "", "mutable document, relative to HUB_ROOT (required)")
		rebase := fs.Bool("rebase", false, "accept the current content as the new agreed base")
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *path == "" {
			fmt.Fprintln(os.Stderr, "conflict record: --path required")
			return 1
		}
		ref, err := conflict.Record(r, *path, *rebase)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			encodeJSON(ref)
			return 0
		}
		fmt.Printf("RECORDED path=%s sha256=%s base=%s size=%d\n", ref.Path, ref.SHA256, ref.BaseSHA, ref.Size)
		return 0
	case "scan":
		fs := flag.NewFlagSet("conflict scan", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		rep, err := conflict.Scan(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			encodeJSON(rep)
		} else {
			for _, f := range rep.Docs {
				fmt.Printf("%-9s %s base=%s values=%d machines=%s\n",
					f.Verdict, f.Path, trunc(f.BaseSHA, 12), len(f.Values), strings.Join(f.Machines, ","))
				fmt.Printf("          action: %s\n", f.Action)
			}
			fmt.Printf("RESULT conflicts=%d changed=%d clean=%d\n", rep.Conflicts, rep.Changed, rep.Clean)
		}
		if rep.Conflicts > 0 {
			return 1
		}
		return 0
	case "find":
		fs := flag.NewFlagSet("conflict find", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		files, err := conflict.Find(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			encodeJSON(files)
		} else {
			for _, f := range files {
				fmt.Printf("SYNC_CONFLICT %s size=%d sha256=%s tag=%s\n", f.Path, f.Size, f.SHA256[:12], f.Origin)
			}
			fmt.Printf("sync_conflict_files=%d (detected only; nothing renamed or deleted)\n", len(files))
		}
		if len(files) > 0 {
			return 1
		}
		return 0
	case "backup":
		fs := flag.NewFlagSet("conflict backup", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		dir, n, err := conflict.Backup(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			encodeJSON(map[string]any{"backup_dir": dir, "copied": n})
			return 0
		}
		fmt.Printf("BACKED_UP %d file(s) -> %s (originals kept in place)\n", n, dir)
		return 0
	default:
		return subNotImplemented("conflict", args[0])
	}
}

func cmdSync(rootFlag string, args []string) int {
	if len(args) == 0 {
		return bareFamilyNI("sync", "boundaries", "template")
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	switch args[0] {
	case "boundaries":
		fs := flag.NewFlagSet("sync boundaries", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "machine-readable output")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		b, err := synclayer.Describe(r)
		if err != nil {
			errExit(err)
			return 1
		}
		if *jsonOut {
			synclayer.WriteJSON(os.Stdout, b)
			return 0
		}
		synclayer.WriteText(os.Stdout, b)
		return 0
	case "template":
		fs := flag.NewFlagSet("sync template", flag.ContinueOnError)
		out := fs.String("out", "", "write the suggested ignore list to this path")
		if err := fs.Parse(args[1:]); err != nil {
			return 1
		}
		if *out == "" {
			if err := synclayer.Render(os.Stdout); err != nil {
				errExit(err)
				return 1
			}
			return 0
		}
		// Hard guard: the Hub must never write a Syncthing ignore file.
		if base := filepath.Base(*out); base == ".stignore" || base == ".stignore-*" {
			fmt.Fprintf(os.Stderr, "REJECT: the Hub never creates or overwrites %s (Syncthing changes require explicit user approval)\n", base)
			return 1
		}
		// joinTarget is the package-wide relative→absolute resolver (audit 04 C10).
		target := joinTarget(r, *out)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			errExit(err)
			return 1
		}
		tmp := filepath.Join(filepath.Dir(target), ".tmp-"+filepath.Base(target))
		f, err := os.Create(tmp)
		if err != nil {
			errExit(err)
			return 1
		}
		if err := synclayer.Render(f); err != nil {
			f.Close()
			os.Remove(tmp)
			errExit(err)
			return 1
		}
		// Streaming output (Render writes incrementally), so atomicio.Write
		// does not apply; fsync before rename for the same durability goal.
		if err := f.Sync(); err != nil {
			f.Close()
			os.Remove(tmp)
			errExit(err)
			return 1
		}
		if err := f.Close(); err != nil {
			os.Remove(tmp)
			errExit(err)
			return 1
		}
		if err := os.Rename(tmp, target); err != nil {
			os.Remove(tmp)
			errExit(err)
			return 1
		}
		fmt.Printf("WROTE %s (suggestion only; review before using as .stignore)\n", target)
		return 0
	default:
		return subNotImplemented("sync", args[0])
	}
}

// short delegates to trunc (audit 04 C11; 12-char window preserved).

func runCASPut(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("cas put", flag.ContinueOnError)
	from := fs.String("from", "", "source file (required)")
	name := fs.String("name", "", "also create a reference with this name")
	expect := fs.String("expect-sha", "", "reject unless content hashes to this value")
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *from == "" {
		fmt.Fprintln(os.Stderr, "cas put: --from required")
		return 1
	}
	sha, size, existed, err := cas.Put(r, *from, *expect, *name)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(map[string]any{"sha256": sha, "size": size, "existed": existed, "ref": *name})
		return 0
	}
	fmt.Printf("PUT sha256=%s size=%d existed=%v ref=%s\n", sha, size, existed, *name)
	return 0
}

func runCASGet(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("cas get", flag.ContinueOnError)
	name := fs.String("name", "", "reference name")
	sha := fs.String("sha", "", "content hash")
	out := fs.String("out", "", "write blob to this path")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	blob, resolved, err := cas.Get(r, *name, *sha)
	if err != nil {
		if errors.Is(err, cas.ErrPending) {
			fmt.Fprintf(os.Stderr, "SYNC_PENDING %s (reference is valid; blob has not arrived — nothing was fabricated or repaired)\n", resolved)
			return exitPending
		}
		errExit(err)
		return 1
	}
	if *out == "" {
		// Audit 04 D9 (user-approved): surface write failures (EPIPE
		// and friends) instead of discarding the error; success paths
		// are unchanged.
		if _, werr := os.Stdout.Write(blob); werr != nil {
			errExit(werr)
			return 1
		}
		fmt.Fprintf(os.Stderr, "OK sha256=%s size=%d (verified against name)\n", resolved, len(blob))
		return 0
	}
	// joinTarget is the package-wide relative→absolute resolver (audit 04 C10).
	target := joinTarget(r, *out)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		errExit(err)
		return 1
	}
	// Durability: O_EXCL temp -> write -> fsync -> rename -> fsync dir.
	// atomicio.Write is deliberately not used: its per-target lockfile
	// (.name.lock) would litter the user's artifact output directory.
	tmp := filepath.Join(filepath.Dir(target), ".tmp-"+filepath.Base(target))
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o444)
	if err != nil {
		errExit(err)
		return 1
	}
	if _, err := f.Write(blob); err != nil {
		f.Close()
		os.Remove(tmp)
		errExit(err)
		return 1
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		errExit(err)
		return 1
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		errExit(err)
		return 1
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		errExit(err)
		return 1
	}
	if d, derr := os.Open(filepath.Dir(target)); derr == nil {
		d.Sync()
		d.Close()
	}
	fmt.Printf("GOT sha256=%s size=%d -> %s\n", resolved, len(blob), target)
	return 0
}

func runCASVerify(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("cas verify", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	checked, corrupt, err := cas.Verify(r)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(map[string]any{"checked": checked, "corrupt": corrupt})
	} else {
		fmt.Printf("VERIFIED checked=%d corrupt=%d\n", checked, len(corrupt))
		for _, c := range corrupt {
			fmt.Println("CORRUPT", c)
		}
	}
	if len(corrupt) > 0 {
		return 1
	}
	return 0
}

func runCASStatus(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("cas status", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	st, err := cas.Status(r)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(st)
		return 0
	}
	fmt.Printf("CAS blobs=%d bytes=%d refs=%d pending=%d corrupt=%d root=%s\n",
		st.Blobs, st.Bytes, st.Refs, len(st.Pending), len(st.Corrupt), st.DataRoot)
	for _, p := range st.Pending {
		fmt.Println("PENDING", p)
	}
	return 0
}

func runCASGc(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("cas gc", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	rep, err := cas.GC(r)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(rep)
		return 0
	}
	fmt.Printf("GC blobs=%d referenced=%d unreferenced=%d deleted=%d\n",
		rep.Blobs, rep.Referenced, len(rep.Unreferenced), rep.Deleted)
	fmt.Println("policy:", rep.Policy)
	return 0
}

func runCASDefault(r *root.Roots, args []string) int {
	return subNotImplemented("cas", args[0])
}

func runSessionAppend(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("session append", flag.ContinueOnError)
	harness := fs.String("harness", "", "harness id (required)")
	kind := fs.String("kind", "event", "event kind")
	payload := fs.String("payload", "", "JSON payload, or - for stdin")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *harness == "" {
		fmt.Fprintln(os.Stderr, "session append: --harness required")
		return 1
	}
	var raw []byte
	if *payload != "" {
		if *payload == "-" {
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				errExit(err)
				return 1
			}
			raw = b
		} else {
			raw = []byte(*payload)
		}
	}
	ev, err := session.Append(r, *harness, *kind, raw)
	if err != nil {
		errExit(err)
		return 1
	}
	fmt.Printf("APPENDED harness=%s seq=%d event_id=%s shard=open-%s.jsonl\n",
		ev.Harness, ev.Seq, ev.EventID, ev.MachineID)
	return 0
}

func runSessionSeal(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("session seal", flag.ContinueOnError)
	harness := fs.String("harness", "", "harness id (required)")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *harness == "" {
		fmt.Fprintln(os.Stderr, "session seal: --harness required")
		return 1
	}
	sh, err := session.Seal(r, *harness)
	if err != nil {
		errExit(err)
		return 1
	}
	fmt.Printf("SEALED harness=%s shard=%s events=%d sha256=%s (immutable)\n",
		sh.Harness, sh.Name, sh.Events, sh.SHA256)
	return 0
}

func runSessionList(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("session list", flag.ContinueOnError)
	harness := fs.String("harness", "", "filter by harness id")
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	shards, err := session.List(r, *harness)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(shards)
		return 0
	}
	for _, s := range shards {
		fmt.Printf("%-14s %-38s %-46s %-7s events=%-4d %s\n",
			s.Harness, s.MachineID, s.Name, s.State, s.Events, s.SHA256[:12])
	}
	fmt.Printf("shards=%d\n", len(shards))
	return 0
}

func runSessionInbox(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("session inbox", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	items, err := session.Inbox(r)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(items)
		return 0
	}
	for _, s := range items {
		fmt.Printf("INBOX %-14s %-38s %-46s events=%d\n", s.Harness, s.MachineID, s.Name, s.Events)
	}
	fmt.Printf("pending_shards=%d\n", len(items))
	return 0
}

func runSessionImport(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("session import", flag.ContinueOnError)
	from := fs.String("from", "", "peer sessions root or peer HUB_ROOT (required)")
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *from == "" {
		fmt.Fprintln(os.Stderr, "session import: --from required")
		return 1
	}
	rep, err := session.Import(r, *from)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(rep)
		return 0
	}
	fmt.Printf("IMPORTED from=%s shards_seen=%d copied=%d skipped_existing=%d shard_conflicts=%d events=%d new=%d duplicate=%d\n",
		rep.From, rep.ShardsSeen, rep.ShardsCopied, rep.ShardsSkipped, rep.ShardConflicts,
		rep.EventsTotal, rep.EventsNew, rep.EventsDuplicate)
	for _, n := range rep.Notes {
		fmt.Println("note:", n)
	}
	return 0
}

func runSessionDefault(r *root.Roots, args []string) int {
	return subNotImplemented("session", args[0])
}

func runBundleCreate(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("bundle create", flag.ContinueOnError)
	repo := fs.String("repo", "", "repo to bundle: hub | shared | projects/<n>/repo (required)")
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *repo == "" {
		fmt.Fprintln(os.Stderr, "bundle create: --repo required")
		return 1
	}
	m, err := bundle.Create(r, *repo)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(m)
		return 0
	}
	fmt.Printf("BUNDLE_CREATED %s repo=%s branch=%s head=%s state=%s\n",
		m.Bundle, m.RepoName, m.Branch, m.Head, m.State)
	return 0
}

func runBundleVerify(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("bundle verify", flag.ContinueOnError)
	bnd := fs.String("bundle", "", "bundle file or name (required)")
	repo := fs.String("repo", "", "also check prerequisites against this repo")
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *bnd == "" {
		fmt.Fprintln(os.Stderr, "bundle verify: --bundle required")
		return 1
	}
	heads, err := bundle.Verify(r, *bnd, *repo)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(map[string]any{"bundle": filepath.Base(*bnd), "heads": heads})
		return 0
	}
	for ref, sha := range heads {
		fmt.Printf("HEAD %-30s %s\n", ref, sha)
	}
	fmt.Printf("BUNDLE_VERIFIED %s heads=%d\n", filepath.Base(*bnd), len(heads))
	return 0
}

func runBundleImport(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("bundle import", flag.ContinueOnError)
	bnd := fs.String("bundle", "", "bundle file or name (required)")
	repo := fs.String("repo", "", "target repo (required)")
	merge := fs.Bool("merge", false, "merge the fetched tip into HEAD (fast-forward only)")
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *bnd == "" || *repo == "" {
		fmt.Fprintln(os.Stderr, "bundle import: --bundle and --repo required")
		return 1
	}
	imp, err := bundle.Import(r, *bnd, *repo, *merge)
	if err != nil {
		errExit(err)
		return 1
	}
	if *jsonOut {
		encodeJSON(imp)
		return 0
	}
	fmt.Printf("BUNDLE_IMPORTED merged=%v into=%s head_after=%s state=IMPORTED\n",
		imp.Merged, *repo, imp.HeadAfter)
	return 0
}

func runBundleList(r *root.Roots, args []string) int {
	fs := flag.NewFlagSet("bundle list", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	ents, err := os.ReadDir(bundle.Dir(r))
	if err != nil && !os.IsNotExist(err) {
		errExit(err)
		return 1
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".bundle") {
			names = append(names, e.Name())
		}
	}
	if *jsonOut {
		encodeJSON(names)
		return 0
	}
	for _, n := range names {
		m, err := bundle.ReadManifest(r, n)
		state := "PENDING"
		head := ""
		if err == nil {
			state, head = m.State, m.Head
		}
		fmt.Printf("%-58s state=%-8s head=%s\n", n, state, head)
	}
	fmt.Printf("bundles=%d\n", len(names))
	return 0
}

func runBundleDefault(r *root.Roots, args []string) int {
	return subNotImplemented("bundle", args[0])
}
