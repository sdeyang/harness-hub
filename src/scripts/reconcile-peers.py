#!/usr/bin/env python3
"""F2 dual-machine reconciliation (READ-ONLY, stdlib only).

Modes:
  --emit-host  : collect THIS machine's facts, print single-line JSON to
                 stdout. The host agent runs this and redirects stdout into
                 the mailbox report file (that redirect is the only write).
  (default)    : collect laptop facts + Syncthing REST, read the host report
                 (HUB_ROOT/_f2-a2a/HOST-REPORT.json), compare, print
                 single-line {"verdict":..., "checks":[{name,laptop,host,ok,note}]}.

Exit codes: 0=PASS, 1=DRIFT, 2=UNREACHABLE.
All-clear = silent: PASS prints NOTHING (only DRIFT/UNREACHABLE print), so the
cron monitor (which hashes whole stdout and treats change-to-empty as a recovery
tick) never wakes the agent on a clean or resolving state. Hard rules: never
writes (stdout only), never prints the Syncthing API key, output is
deterministic (no timestamps) so a cron monitor can diff it.
"""
import glob
import hashlib
import json
import os
import subprocess
import sys
import time
import urllib.request
import xml.etree.ElementTree as ET

HUB_ROOT = os.environ.get("HUB_ROOT") or "/home/user/harness-hub"
FOLDER = "harness-hub"            # Syncthing folder id
HOST_PREFIX = "DJ64G63"           # host Syncthing device-id prefix
LAPTOP_PREFIX = "2TNDDXO"         # laptop prefix (host report uses this)
REPORT_REL = "_f2-a2a/HOST-REPORT.json"
STALE_MAX_S = 24 * 3600           # host report older than this -> UNREACHABLE
SCHEMA = "f2-host-report-v1"


def sh(args, cwd=None):
    p = subprocess.run(args, cwd=cwd, capture_output=True, text=True)
    return p.returncode, p.stdout, p.stderr


def git_head(repo):
    rc, out, _ = sh(["git", "-C", repo, "rev-parse", "HEAD"])
    return out.strip() if rc == 0 else "MISSING(rc=%d)" % rc


def git_head_ts(repo):
    """Epoch of the last commit (committer time). -1 when unavailable.

    Used to tell a stale-snapshot head mismatch (the host report was emitted
    before this laptop's last commit, so it could not know about it) from real
    divergence. See reconcile() head-check downgrade.
    """
    rc, out, _ = sh(["git", "-C", repo, "log", "-1", "--format=%ct"])
    try:
        return int(out.strip()) if rc == 0 else -1
    except ValueError:
        return -1


def porcelain(repo):
    rc, out, _ = sh(["git", "-C", repo, "status", "--porcelain"])
    return len([l for l in out.splitlines() if l.strip()]) if rc == 0 else -1


def stignore_sha():
    p = os.path.join(HUB_ROOT, ".stignore")
    if not os.path.exists(p):
        return "MISSING"
    return hashlib.sha256(open(p, "rb").read()).hexdigest()


def hub_bin():
    for c in (os.path.expanduser("~/.local/bin/hub"),
              os.path.join(HUB_ROOT, "hub", "dist", "bin", "hub")):
        if os.path.exists(c):
            return c
    return None


def doctor():
    """Return (rc, sorted warn names). `hub doctor` w/o --fix is read-only."""
    b = hub_bin()
    if not b:
        return -1, ["HUB_BIN_MISSING"]
    rc, out, _ = sh([b, "doctor", "--json"])
    try:
        d = json.loads(out)
        warns = sorted(c.get("name", "?") for c in d.get("checks", [])
                       if c.get("status") == "warn")
        return int(d.get("exit", rc)), warns
    except Exception:
        return rc, ["DOCTOR_JSON_UNPARSEABLE"]


def syncthing():
    """Local Syncthing GUI REST. NEVER include the apikey in any output."""
    out = {"folder_state": "?", "need_items": -1, "need_bytes": -1,
           "completion_self": -1, "errors": -1,
           "peer_connected": False, "peer_paused": False, "peer_seen": False}
    cfg = next((p for p in (os.path.expanduser("~/.local/state/syncthing/config.xml"),
                            os.path.expanduser("~/.config/syncthing/config.xml"))
                if os.path.exists(p)), None)
    if not cfg:
        out["error"] = "config.xml not found"
        return out
    try:
        root = ET.parse(cfg).getroot()
        apikey = root.findtext("gui/apikey") or ""
        addr = (root.findtext("gui/address") or "127.0.0.1:8384") \
            .replace("0.0.0.0", "127.0.0.1")
        if not addr.startswith("http"):
            addr = "http://" + addr
        hdr = "X-API" + "-Key"

        def get(path):
            req = urllib.request.Request(addr + path, headers={hdr: apikey})
            with urllib.request.urlopen(req, timeout=15) as r:
                return json.loads(r.read().decode())

        dbst = get("/rest/db/status?folder=" + FOLDER)
        out["folder_state"] = dbst.get("state", "?")
        out["need_items"] = int(dbst.get("needTotalItems", -1))
        out["need_bytes"] = int(dbst.get("needBytes", -1))
        out["errors"] = int(dbst.get("errors", 0))
        comp = get("/rest/db/completion?device=%s&folder=%s"
                   % (root.get("myID") or "", FOLDER))
        out["completion_self"] = int(comp.get("completion", -1))
        conns = get("/rest/system/connections")
        for dev, c in (conns.get("connections") or {}).items():
            if dev.startswith(HOST_PREFIX) or dev.startswith(LAPTOP_PREFIX):
                out["peer_seen"] = True
                out["peer_connected"] = bool(c.get("connected"))
                out["peer_paused"] = bool(c.get("paused"))
    except Exception as e:
        out["error"] = "%s: %s" % (type(e).__name__, str(e)[:120])
    return out


def collect():
    hub_rc, warns = doctor()
    return {
        "schema": SCHEMA,
        "hostname": os.uname().nodename,
        "hub_head": git_head(os.path.join(HUB_ROOT, "hub")),
        "shared_head": git_head(os.path.join(HUB_ROOT, "shared")),
        "hub_head_ts": git_head_ts(os.path.join(HUB_ROOT, "hub")),
        "shared_head_ts": git_head_ts(os.path.join(HUB_ROOT, "shared")),
        "hub_porcelain": porcelain(os.path.join(HUB_ROOT, "hub")),
        "shared_porcelain": porcelain(os.path.join(HUB_ROOT, "shared")),
        "stignore_sha256": stignore_sha(),
        "doctor_rc": hub_rc,
        "doctor_warns": warns,
        "syncthing": syncthing(),
    }


def ck(name, laptop, host, ok, note=""):
    return {"name": name, "laptop": laptop, "host": host, "ok": bool(ok),
            "note": note}


def sync_converged(s):
    return (s.get("folder_state") == "idle" and s.get("need_items") == 0
            and s.get("completion_self") == 100 and s.get("errors") == 0)


def sync_view(s):
    return {"state": s.get("folder_state"), "needItems": s.get("need_items"),
            "needBytes": s.get("need_bytes"), "completion": s.get("completion_self"),
            "errors": s.get("errors")}


def reconcile(lap, report_path):
    checks = []
    if not os.path.exists(report_path):
        return "UNREACHABLE", [ck("host_report", "requested", "MISSING", False,
                                  "no host report at " + REPORT_REL)]
    try:
        host = json.load(open(report_path))
        assert host.get("schema") == SCHEMA
    except Exception as e:
        return "UNREACHABLE", [ck("host_report", "requested", "UNPARSEABLE",
                                  False, type(e).__name__)]
    report_mtime = os.path.getmtime(report_path)
    age = time.time() - report_mtime
    if age > STALE_MAX_S:
        return "UNREACHABLE", [ck("host_report", "requested", "STALE", False,
                                  "report older than 24h")]
    if host.get("hostname") == lap.get("hostname"):
        return "UNREACHABLE", [ck("host_report", lap.get("hostname"),
                                  host.get("hostname"), False,
                                  "report from same hostname: not a peer")]

    def head_ck(name, head_key, ts_key):
        """Head equality, downgraded to a note on stale-snapshot false positives.

        The host report is a once-daily snapshot. When this laptop committed
        AFTER the report was emitted, the report could not know about the new
        head, so a mismatch is expected — not actionable drift (the host's own
        hub-sync-audit cron self-heals alignment every 30m). Only a mismatch
        with a report emitted at-or-after the laptop's last commit is real.
        Comparison is laptop commit epoch vs report file mtime (host clock,
        Syncthing-preserved); both machines are NTP-synced owner devices.
        """
        lh, hh = lap[head_key], host.get(head_key)
        if lh == hh:
            return ck(name, lh, hh, True)
        if lap.get(ts_key, -1) > report_mtime:
            return ck(name, lh, hh, True,
                      "stale snapshot: report predates laptop commit; "
                      "mismatch expected, host cron self-heals")
        return ck(name, lh, hh, False)

    checks.append(head_ck("hub_head", "hub_head", "hub_head_ts"))
    checks.append(head_ck("shared_head", "shared_head", "shared_head_ts"))
    checks.append(ck("hub_porcelain", lap["hub_porcelain"], host["hub_porcelain"],
                     lap["hub_porcelain"] == 0 and host["hub_porcelain"] == 0))
    checks.append(ck("shared_porcelain", lap["shared_porcelain"],
                     host["shared_porcelain"],
                     lap["shared_porcelain"] == 0 and host["shared_porcelain"] == 0))
    checks.append(ck("stignore_sha256", lap["stignore_sha256"],
                     host["stignore_sha256"],
                     lap["stignore_sha256"] == host["stignore_sha256"]))
    checks.append(ck("doctor_rc", lap["doctor_rc"], host["doctor_rc"],
                     lap["doctor_rc"] == host["doctor_rc"]))
    dw = set(lap["doctor_warns"]) ^ set(host.get("doctor_warns", []))
    checks.append(ck("doctor_warns", lap["doctor_warns"],
                     host.get("doctor_warns", []), not dw,
                     "symmetric-diff=" + json.dumps(sorted(dw)) if dw else ""))
    ls, hs = lap["syncthing"], host.get("syncthing", {})
    checks.append(ck("syncthing_folder", sync_view(ls), sync_view(hs),
                     sync_converged(ls) and sync_converged(hs)))
    lp = {"connected": ls.get("peer_connected"), "paused": ls.get("peer_paused"),
                          "seen": ls.get("peer_seen")}
    hp = {"connected": hs.get("peer_connected"), "paused": hs.get("peer_paused"),
          "seen": hs.get("peer_seen")}
    checks.append(ck("syncthing_peer", lp, hp,
                     ls.get("peer_connected") and not ls.get("peer_paused")
                     and hs.get("peer_connected") and not hs.get("peer_paused"),
                     "laptop sees " + HOST_PREFIX + ", host sees " + LAPTOP_PREFIX))
    verdict = "PASS" if all(c["ok"] for c in checks) else "DRIFT"
    return verdict, checks


def main():
    if "--emit-host" in sys.argv:
        print(json.dumps(collect(), ensure_ascii=False, sort_keys=True))
        return 0
    lap = collect()
    verdict, checks = reconcile(lap, os.path.join(HUB_ROOT, REPORT_REL))
    if verdict == "PASS":
        # All-clear = silent (same contract as hub-sync-audit; the cron monitor
        # treats a change-to-empty as a recovery tick, see hermes cron/monitor.py).
        # PASS prints nothing, so a stale-snapshot head downgrade (verdict stays
        # PASS) and a DRIFT->PASS resolution both stay silent — no false wake.
        # Only actionable verdicts (DRIFT/UNREACHABLE) print, for the agent to
        # report. The monitor hashes whole stdout, so any always-on field would
        # wake on every change; silence is what makes PASS stable.
        return 0
    print(json.dumps({"verdict": verdict, "checks": checks},
                     ensure_ascii=False, sort_keys=True))
    return {"PASS": 0, "DRIFT": 1}.get(verdict, 2)


if __name__ == "__main__":
    sys.exit(main())
