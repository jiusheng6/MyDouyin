#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: scripts/ops/triage-candidates.sh [--precheck] [--repo <owner/repo>] [--limit <N>] [--input <json-file>] [--json]

Deterministic 0-token preCheck and structured work queue builder for mydouyin-ops.

Options:
  --precheck          Exit 2 with no stdout if 0 actionable candidates; exit 0 with summary if >=1
  --repo <owner/repo> GitHub repository passed to gh (-R)
  --limit <N>         Maximum open issues to fetch (default: 200)
  --input <json-file> Read open issues JSON array from local file instead of calling gh
  --json              Emit machine-readable JSON
  -h, --help          Show this help
EOF
}

PRECHECK="0"
REPO=""
LIMIT="200"
INPUT_FILE=""
JSON_ONLY="0"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --precheck)
      PRECHECK="1"
      shift
      ;;
    --repo)
      [[ $# -ge 2 ]] || { echo "error: --repo requires a value" >&2; exit 1; }
      REPO="$2"
      shift 2
      ;;
    --limit)
      [[ $# -ge 2 ]] || { echo "error: --limit requires a value" >&2; exit 1; }
      LIMIT="$2"
      shift 2
      ;;
    --input)
      [[ $# -ge 2 ]] || { echo "error: --input requires a value" >&2; exit 1; }
      INPUT_FILE="$2"
      shift 2
      ;;
    --json)
      JSON_ONLY="1"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown argument: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if ! [[ "$LIMIT" =~ ^[1-9][0-9]*$ ]]; then
  echo "error: --limit must be a positive integer: $LIMIT" >&2
  exit 1
fi

python3 - "$PRECHECK" "$REPO" "$LIMIT" "$INPUT_FILE" "$JSON_ONLY" <<'PY'
import json
import re
import subprocess
import sys

precheck = sys.argv[1] == "1"
repo = sys.argv[2]
limit = sys.argv[3]
input_file = sys.argv[4]
json_only = sys.argv[5] == "1"

EXCLUDE_ALWAYS = {
    "bot:working",
    "fixed-in-main",
    "needs-info",
    "stale-version",
    "wishlist",
    "triage:deep-dive",
    "wontfix",
    "duplicate",
    "question",
    "invalid",
}

MOBILE_LABELS = {
    "platform:android",
    "platform:android-tv",
    "platform:ios",
    "lane:android-tv",
    "lane:ios",
}

LANE_CONCURRENCY = {
    "lane:isolated-mode": "parallel",
    "lane:plugin": "parallel",
    "lane:desktop-shell": "serial",
    "lane:media-win": "serial",
    "lane:android-tv": "serial",
    "lane:ios": "serial",
}

MOBILE_TITLE_RE = re.compile(
    r"(?<![A-Za-z])(?:android|ios|iphone|ipad)(?![A-Za-z])|安卓|电视版|电视端|电视上|\[tv\]|\d+\.\d+\.\d+-tv|(?<![A-Za-z])tv端",
    re.IGNORECASE,
)


def extract_labels(issue):
    raw_labels = issue.get("labels") or []
    names = []
    for item in raw_labels:
        if isinstance(item, dict):
            name = str(item.get("name") or "").strip()
        else:
            name = str(item).strip()
        if name:
            names.append(name)
    return names


def classify_track(labels_lower, title):
    if labels_lower & MOBILE_LABELS:
        return "mobile"
    if MOBILE_TITLE_RE.search(title or ""):
        return "mobile"
    return "desktop"


def classify_group(track, labels_lower):
    if track == "desktop":
        for lane in ("lane:media-win", "lane:desktop-shell", "lane:plugin"):
            if lane in labels_lower:
                return f"desktop:{lane}"
    elif track == "mobile":
        if "lane:ios" in labels_lower:
            return "mobile:lane:ios"
    modes = sorted(l for l in labels_lower if l.startswith("mode:"))
    if modes:
        return f"{track}:{modes[0]}"
    special_lanes = sorted(
        l for l in labels_lower
        if l.startswith("lane:") and l not in {"lane:isolated-mode", "lane:android-tv", "lane:feature"}
    )
    if special_lanes:
        return f"{track}:{special_lanes[0]}"
    areas = sorted(l for l in labels_lower if l.startswith("area:"))
    if areas:
        return f"{track}:{areas[0]}"
    return f"{track}:general"


def resolve_execution_lane(track, labels_lower):
    if track == "mobile":
        if "lane:ios" in labels_lower or "platform:ios" in labels_lower:
            return "lane:ios"
        return "lane:android-tv"
    for lane in (
        "lane:media-win",
        "lane:desktop-shell",
        "lane:plugin",
        "lane:isolated-mode",
    ):
        if lane in labels_lower:
            return lane
    if "mode:plugin" in labels_lower:
        return "lane:plugin"
    modes = [l for l in labels_lower if l.startswith("mode:")]
    if len(modes) == 1 and "area:window" not in labels_lower:
        return "lane:isolated-mode"
    return "lane:desktop-shell"


def load_issues():
    if input_file:
        try:
            with open(input_file, "r", encoding="utf-8") as fh:
                data = json.load(fh)
        except Exception as exc:
            print(f"error: failed to read --input {input_file}: {exc}", file=sys.stderr)
            sys.exit(1)
        if not isinstance(data, list):
            print("error: --input JSON must be an array of issues", file=sys.stderr)
            sys.exit(1)
        return data

    cmd = [
        "gh", "issue", "list",
        "--state", "open",
        "--limit", str(limit),
        "--json", "number,title,body,labels,createdAt,updatedAt,comments,author",
    ]
    if repo:
        cmd.extend(["-R", repo])
    proc = subprocess.run(cmd, capture_output=True, text=True)
    if proc.returncode != 0:
        msg = (proc.stderr or proc.stdout).strip()
        print(f"error: gh issue list failed: {msg}", file=sys.stderr)
        sys.exit(1)
    try:
        data = json.loads(proc.stdout)
    except json.JSONDecodeError as exc:
        print(f"error: invalid JSON from gh issue list: {exc}", file=sys.stderr)
        sys.exit(1)
    return data


issues = load_issues()

candidates = []
fixed_in_main = {"desktop": 0, "mobile": 0, "total": 0}
needs_decision = 0
review_buckets = {
    "core_feature": 0,
    "tweak_batch": 0,
    "wishlist": 0,
    "deep_dive": 0,
}

for issue in issues:
    state = str(issue.get("state") or "OPEN").upper()
    if state != "OPEN":
        continue

    number = issue.get("number")
    title = str(issue.get("title") or "").strip()
    labels = extract_labels(issue)
    labels_lower = {l.lower() for l in labels}
    track = classify_track(labels_lower, title)
    closed_like = bool(labels_lower & {"fixed-in-main", "wontfix", "duplicate", "invalid"})

    if "fixed-in-main" in labels_lower:
        fixed_in_main[track] += 1
        fixed_in_main["total"] += 1

    if not closed_like:
        if "triage:deep-dive" in labels_lower:
            review_buckets["deep_dive"] += 1
        elif "wishlist" in labels_lower:
            review_buckets["wishlist"] += 1

    is_feature_only = "lane:feature" in labels_lower or (
        "enhancement" in labels_lower and "bug" not in labels_lower
    )
    is_approved = "approved" in labels_lower

    if not closed_like and is_feature_only and not is_approved and "wishlist" not in labels_lower:
        needs_decision += 1
        if "feature:tweak" in labels_lower:
            review_buckets["tweak_batch"] += 1
        else:
            review_buckets["core_feature"] += 1

    if labels_lower & EXCLUDE_ALWAYS:
        continue
    if is_feature_only and not is_approved:
        continue

    group = classify_group(track, labels_lower)
    lane = resolve_execution_lane(track, labels_lower)
    concurrency = LANE_CONCURRENCY.get(lane, "serial")
    priority = "P0" if "p0:critical" in labels_lower else "P1"
    author_obj = issue.get("author")
    author = author_obj.get("login", "") if isinstance(author_obj, dict) else str(author_obj or "")
    comments = issue.get("comments")
    comment_count = len(comments) if isinstance(comments, list) else (int(comments) if isinstance(comments, int) else 0)

    candidates.append({
        "number": number,
        "title": title,
        "priority": priority,
        "track": track,
        "lane": lane,
        "concurrency": concurrency,
        "group": group,
        "labels": labels,
        "createdAt": issue.get("createdAt") or "",
        "updatedAt": issue.get("updatedAt") or "",
        "author": author,
        "commentCount": comment_count,
    })

candidates.sort(key=lambda c: (0 if c["priority"] == "P0" else 1, c["track"], c["group"], int(c["number"] or 0)))

groups = {}
for c in candidates:
    groups.setdefault(c["group"], []).append(c["number"])

payload = {
    "total_open": len(issues),
    "candidate_count": len(candidates),
    "candidates": candidates,
    "groups": groups,
    "fixed_in_main": fixed_in_main,
    "needs_decision": needs_decision,
    "review_buckets": review_buckets,
}

if precheck and len(candidates) == 0:
    print(
        f"triage-candidates: 0 actionable candidates "
        f"(fixed_in_main: desktop={fixed_in_main['desktop']}, mobile={fixed_in_main['mobile']}; "
        f"needs_decision={needs_decision}, deep_dive={review_buckets['deep_dive']}, "
        f"wishlist={review_buckets['wishlist']})",
        file=sys.stderr,
    )
    sys.exit(2)

if json_only:
    print(json.dumps(payload, ensure_ascii=False, indent=2))
    sys.exit(0)

print(
    f"Actionable candidates: {len(candidates)} "
    f"(fixed_in_main: desktop={fixed_in_main['desktop']}, mobile={fixed_in_main['mobile']}; "
    f"needs_decision={needs_decision} [core={review_buckets['core_feature']}, tweak={review_buckets['tweak_batch']}], "
    f"deep_dive={review_buckets['deep_dive']}, wishlist={review_buckets['wishlist']})"
)
if candidates:
    print(f"{'ISSUE':<8} {'PRIO':<5} {'CONC':<9} {'TRACK':<8} {'GROUP':<26} TITLE")
    for c in candidates:
        num_str = f"#{c['number']}"
        print(f"{num_str:<8} {c['priority']:<5} {c['concurrency']:<9} {c['track']:<8} {c['group']:<26} {c['title']}")
sys.exit(0)
PY
