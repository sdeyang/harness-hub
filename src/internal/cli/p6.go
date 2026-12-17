// P6 command family: update check/plan/stage/apply/status/history/rollback + self update.
// Bare `update` and `self` remain NOT_IMPLEMENTED (P1 gate line ~166 invariant).
//
// Flag handling: Go's flag package stops at the first positional argument.
// Since `update plan <id> --json` puts the id before flags, we pre-extract
// boolean/value flags manually (same pattern as `knowledge search`).
package cli

import (
	"fmt"
	"os"

	"hub/internal/update"
)

// extractFlags pulls known flags out of args, returning their values and the
// remaining positional arguments. Handles --flag and --flag=value forms.
func extractFlags(args []string) (jsonOut, offline, dryRun bool, to string, pos []string, unknown []string) {
	// Audit 04 D1 (user-approved 2026-12-18): unknown dash-prefixed flags
	// used to be SILENTLY DROPPED — a typo'd --dry-run made the 15-step
	// activation transaction run for real, and `--jsonx` downgraded JSON
	// requests to human output at rc=0. Unknown flags are now reported and
	// the caller fails with rc=1.
	vals, bools, pos, unknown, dangling := flagscan(args, map[string]bool{
		"json": false, "offline": false, "dry-run": false, "to": true,
	})
	jsonOut = bools["json"]
	offline = bools["offline"]
	dryRun = bools["dry-run"]
	if fv, ok := vals["to"]; ok {
		to = fv.Val
	}
	for _, d := range dangling {
		unknown = append(unknown, d+" (requires a value)")
	}
	return
}

// rejectUnknownFlags prints the unknown-flag line plus the command's usage
// and is the single rc=1 gate for extractFlags consumers (audit 04 D1).
func rejectUnknownFlags(unknown []string, usage string) (int, bool) {
	if len(unknown) == 0 {
		return 0, false
	}
	fmt.Fprintf(os.Stderr, "unknown flag %q\n", unknown[0])
	fmt.Fprintln(os.Stderr, usage)
	return 1, true
}

func cmdUpdate(rootFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: hub update (subcommands: check, plan, stage, apply, status, history, rollback)\n")
		return 3
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "check":
		return updateCheck(rootFlag, rest)
	case "plan":
		return updatePlan(rootFlag, rest)
	case "stage":
		return updateStage(rootFlag, rest)
	case "apply":
		return updateApply(rootFlag, rest)
	case "status":
		return updateStatus(rootFlag, rest)
	case "history":
		return updateHistory(rootFlag, rest)
	case "rollback":
		return updateRollback(rootFlag, rest)
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: hub update %s (unknown subcommand)\n", sub)
		return 3
	}
}

func cmdSelf(rootFlag string, args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: hub self (subcommands: update)\n")
		return 3
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "update":
		return selfUpdate(rootFlag, rest)
	default:
		fmt.Fprintf(os.Stderr, "NOT_IMPLEMENTED: hub self %s (unknown subcommand)\n", sub)
		return 3
	}
}

func updateCheck(rootFlag string, args []string) int {
	jsonOut, offline, _, _, _, unknown := extractFlags(args)
	if rc, bad := rejectUnknownFlags(unknown, "usage: hub update check [--json] [--offline]"); bad {
		return rc
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	report, err := update.Check(r, offline)
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		encodeJSON(report)
	} else {
		for _, cr := range report.Results {
			line := fmt.Sprintf("%-20s %-18s pinned=%s", cr.ID, cr.Status, cr.Pinned)
			if cr.Latest != "" {
				line += fmt.Sprintf(" latest=%s", cr.Latest)
			}
			if cr.Detail != "" {
				line += fmt.Sprintf("  (%s)", cr.Detail)
			}
			fmt.Println(line)
		}
		fmt.Printf("check: %d components, offline=%v\n", len(report.Results), report.Offline)
	}
	return 0
}

func updatePlan(rootFlag string, args []string) int {
	jsonOut, offline, _, _, pos, unknown := extractFlags(args)
	if rc, bad := rejectUnknownFlags(unknown, "usage: hub update plan [--json] [--offline]"); bad {
		return rc
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	if len(pos) == 0 {
		fmt.Fprintf(os.Stderr, "usage: hub update plan <component-id> [--json] [--offline]\n")
		return 1
	}
	doc, err := update.Plan(r, pos[0], offline)
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		encodeJSON(doc)
	} else {
		fmt.Printf("Component:  %s\n", doc.ComponentID)
		fmt.Printf("Current:    %s (commit %s)\n", doc.CurrentVersion, doc.CurrentCommit)
		if doc.TargetVersion != "" {
			fmt.Printf("Target:     %s (bump: %s)\n", doc.TargetVersion, doc.Bump)
		}
		fmt.Printf("License:    %s\n", doc.License)
		fmt.Printf("Adapter:    %s\n", doc.Adapter)
		fmt.Printf("Approval:   requires_user_approval=%v\n", doc.RequiresUserApproval)
		for _, r := range doc.ApprovalReasons {
			fmt.Printf("  REASON: %s\n", r)
		}
		fmt.Printf("Replay:     %d checklist items\n", len(doc.ReplayChecklist))
		for _, c := range doc.ReplayChecklist {
			fmt.Printf("  - %s\n", c)
		}
		for _, n := range doc.Notes {
			fmt.Printf("Note:     %s\n", n)
		}
	}
	return 0
}

func updateStage(rootFlag string, args []string) int {
	jsonOut, _, _, _, pos, unknown := extractFlags(args)
	if rc, bad := rejectUnknownFlags(unknown, "usage: hub update stage [<component>] [--json]"); bad {
		return rc
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	if len(pos) == 0 {
		fmt.Fprintf(os.Stderr, "usage: hub update stage <component-id> [--json]\n")
		return 1
	}
	result, err := update.Stage(r, pos[0], update.StageOptions{})
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		encodeJSON(result)
	} else {
		fmt.Printf("Generation: %s\n", result.Generation)
		fmt.Printf("Staging:    %s\n", result.StagingDir)
		fmt.Printf("Component:  %s v%s\n", result.ComponentID, result.Version)
		fmt.Printf("Commit:     %s\n", result.Commit)
		fmt.Printf("Tree:       %s\n", result.TreeHash)
		fmt.Printf("Files:      %d\n", result.FileCount)
		fmt.Printf("Tests:\n")
		for _, t := range result.Tests {
			fmt.Printf("  [%s] %s", t.Result, t.Name)
			if t.Detail != "" {
				fmt.Printf(" (%s)", t.Detail)
			}
			fmt.Println()
		}
	}
	return 0
}

func updateApply(rootFlag string, args []string) int {
	jsonOut, _, dryRun, _, pos, unknown := extractFlags(args)
	if rc, bad := rejectUnknownFlags(unknown, "usage: hub update apply [<component>] [--dry-run] [--json]"); bad {
		return rc
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	if len(pos) == 0 {
		fmt.Fprintf(os.Stderr, "usage: hub update apply <component-id> [--json] [--dry-run]\n")
		return 1
	}
	report, err := update.Apply(r, pos[0], update.ApplyOptions{DryRun: dryRun})
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		encodeJSON(report)
	} else {
		fmt.Printf("Component: %s\n", report.ComponentID)
		fmt.Printf("Mode:      %s\n", map[bool]string{true: "DRY-RUN", false: "EXECUTE"}[report.DryRun])
		fmt.Printf("Result:    %s\n", report.Result)
		fmt.Printf("Approval:  required=%v\n", report.ApprovalRequired)
		fmt.Printf("\n15-step transaction:\n")
		for _, s := range report.Steps {
			fmt.Printf("  %2d. %-24s %s\n", s.N, s.Action, s.Detail)
		}
		fmt.Printf("\nImpact list:\n")
		for _, imp := range report.ImpactList {
			fmt.Printf("  - %s\n", imp)
		}
		if report.Detail != "" {
			fmt.Printf("\n%s\n", report.Detail)
		}
	}
	return 0
}

func updateStatus(rootFlag string, args []string) int {
	jsonOut, _, _, _, _, unknown := extractFlags(args)
	if rc, bad := rejectUnknownFlags(unknown, "usage: hub update status [--json]"); bad {
		return rc
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	report, err := update.Status(r)
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		encodeJSON(report)
	} else {
		fmt.Printf("Current:    %v", report.CurrentPresent)
		if report.CurrentTarget != "" {
			fmt.Printf(" -> %s", report.CurrentTarget)
		}
		fmt.Println()
		fmt.Printf("Generations: %d (healthy: %d)\n", len(report.Generations), report.HealthyCount)
		for _, g := range report.Generations {
			fmt.Printf("  - %s\n", g)
		}
		fmt.Printf("Releases:  %d\n", len(report.Releases))
		for _, rel := range report.Releases {
			fmt.Printf("  - %s\n", rel)
		}
		fmt.Printf("History:   %d entries\n", report.HistoryEntries)
		for _, w := range report.Warnings {
			fmt.Printf("WARNING:   %s\n", w)
		}
	}
	return 0
}

func updateHistory(rootFlag string, args []string) int {
	jsonOut, _, _, _, _, unknown := extractFlags(args)
	if rc, bad := rejectUnknownFlags(unknown, "usage: hub update history [--json]"); bad {
		return rc
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	entries, err := update.ReadHistory(r)
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		encodeJSON(entries)
	} else {
		if len(entries) == 0 {
			fmt.Println("No update history recorded.")
			return 0
		}
		for _, e := range entries {
			fmt.Printf("%s  %-12s %-20s %-12s %s\n", e.TimestampUTC, e.Operation, e.ComponentID, e.Result, e.Detail)
		}
	}
	return 0
}

func updateRollback(rootFlag string, args []string) int {
	jsonOut, _, _, to, _, unknown := extractFlags(args)
	if rc, bad := rejectUnknownFlags(unknown, "usage: hub update rollback [--to <generation>] [--json]"); bad {
		return rc
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	result, err := update.Rollback(r, update.RollbackOptions{ToGeneration: to})
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		encodeJSON(result)
	} else {
		fmt.Printf("Success:  %v\n", result.Success)
		fmt.Printf("Detail:   %s\n", result.Detail)
		fmt.Printf("UserData: preserved=%v\n", result.UserDataPreserved)
		fmt.Printf("Smoke:    passed=%v\n", result.SmokeTestPassed)
	}
	if !result.Success {
		return 1
	}
	return 0
}

func selfUpdate(rootFlag string, args []string) int {
	jsonOut, offline, _, _, _, unknown := extractFlags(args)
	if rc, bad := rejectUnknownFlags(unknown, "usage: hub self update [--json] [--offline]"); bad {
		return rc
	}
	r, ok := resolve(rootFlag)
	if !ok {
		return 1
	}
	result, err := update.SelfUpdate(r, offline)
	if err != nil {
		errExit(err)
		return 1
	}
	if jsonOut {
		encodeJSON(result)
	} else {
		fmt.Printf("Self-update check (all managed integrations):\n")
		for _, cr := range result.Components {
			fmt.Printf("  %-20s %s\n", cr.ID, cr.Status)
		}
		fmt.Printf("\n%s\n", result.Detail)
		fmt.Printf("Note: no systemd timer installed; no activation without user approval.\n")
	}
	return 0
}
