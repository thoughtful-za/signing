#!/usr/bin/env python3
"""Report on answers box usage records.

Usage:
  python3 scripts/ask-report.py 2026-12-25
  python3 scripts/ask-report.py 2026-12-20 2026-12-25
  python3 scripts/ask-report.py 2026-12-25 --json

Reads the private records under ask-log/YYYY/MM/DD/ in the bucket
signing-docs-600891677675 (days are South African days, SAST), using the AWS
CLI with the credentials in the environment. Only that prefix is listed.

Question and answer text is untrusted visitor data. It is only printed, cut to
one line, with control characters removed. It is never run or acted on.
"""
import argparse
import collections
import datetime as dt
import json
import os
import re
import subprocess
import sys
import tempfile

BUCKET = os.environ.get("ASK_LOG_BUCKET", "signing-docs-600891677675")
PREFIX = "ask-log/"
REGION = os.environ.get("AWS_DEFAULT_REGION", "af-south-1")

STOP = set("""a an the and or to of in on for is it my me i you your how do does can what where why when with
this that be are was have has from at by as if not no please signing sign co za""".split())


class AWSError(Exception):
    pass


def aws(*args):
    env = dict(os.environ)
    env.setdefault("AWS_DEFAULT_REGION", REGION)
    p = subprocess.run(["aws", *args], capture_output=True, text=True, env=env)
    if p.returncode != 0:
        err = p.stderr.strip()
        if "AccessDenied" in err or "Access Denied" in err or "not authorized" in err:
            action = "s3:GetObject" if len(args) > 1 and args[1] == "get-object" else "s3:ListBucket"
            raise AWSError(
                "Access denied: the AWS credentials in use are not allowed %s on s3://%s/%s. "
                "Nothing was read. Ask for that permission to be added, then run this again." % (action, BUCKET, PREFIX)
            )
        raise AWSError("AWS CLI failed: " + err[:300])
    return p.stdout


def get_record(key):
    """Download one record to a temp file and return its text.

    AWS CLI v1 needs --key and an outfile, and writing to /dev/stdout is not
    reliable, so the object goes to a temporary file that is removed after."""
    fd, path = tempfile.mkstemp(prefix="ask-report-", suffix=".json")
    os.close(fd)
    try:
        aws("s3api", "get-object", "--bucket", BUCKET, "--key", key, path)
        with open(path, encoding="utf-8") as f:
            return f.read()
    finally:
        try:
            os.remove(path)
        except OSError:
            pass


def safe(text, n=220):
    """Make untrusted text safe to show: one line, no control or escape characters."""
    text = "".join(ch if ch.isprintable() else " " for ch in str(text))
    text = re.sub(r"\s+", " ", text).strip()
    return text if len(text) <= n else text[: n - 1] + "..."


def days(start, end):
    d = start
    while d <= end:
        yield d
        d += dt.timedelta(days=1)


def load(start, end, local_dir=None):
    records = []
    for d in days(start, end):
        prefix = PREFIX + d.strftime("%Y/%m/%d") + "/"
        if local_dir:
            folder = os.path.join(local_dir, prefix)
            for name in sorted(os.listdir(folder)) if os.path.isdir(folder) else []:
                if name.endswith(".json"):
                    with open(os.path.join(folder, name), encoding="utf-8") as f:
                        records.append(json.load(f))
            continue
        token = None
        while True:
            args = ["s3api", "list-objects-v2", "--bucket", BUCKET, "--prefix", prefix, "--output", "json"]
            if token:
                args += ["--continuation-token", token]
            out = json.loads(aws(*args) or "{}")
            for obj in out.get("Contents") or []:
                key = obj["Key"]
                if not key.startswith(PREFIX) or not key.endswith(".json"):
                    continue
                body = get_record(key)
                try:
                    records.append(json.loads(body))
                except json.JSONDecodeError:
                    print("skipped unreadable record", safe(key), file=sys.stderr)
            token = out.get("NextContinuationToken")
            if not token:
                break
    records.sort(key=lambda r: str(r.get("time", "")))
    return records


def topics(records, n=10):
    c = collections.Counter()
    for r in records:
        words = {w for w in re.findall(r"[a-z0-9]+", str(r.get("question", "")).lower()) if w not in STOP and len(w) > 2}
        c.update(words)
    return c.most_common(n)


def report(records, start, end):
    status = collections.Counter(r.get("status", "?") for r in records)
    votes = collections.Counter(r.get("help", "") for r in records)
    cost = sum(float(r.get("cost_usd") or 0) for r in records)
    times = sorted(int(r.get("response_ms") or 0) for r in records)
    span = start.isoformat() if start == end else start.isoformat() + " to " + end.isoformat()
    print("Answers box usage, " + span + " (SAST days)")
    print("Questions: %d" % len(records))
    for k in ("answered", "didnt_know", "daily_limit", "error"):
        print("  %s: %d" % (k, status.get(k, 0)))
    print("Cost: US$%.4f" % cost)
    if times:
        print("Response time: median %d ms, slowest %d ms" % (times[len(times) // 2], times[-1]))
    print("Votes: Yes %d, No %d, none %d" % (votes.get("yes", 0), votes.get("no", 0), votes.get("", 0)))

    def section(title, rows):
        print("\n%s: %d" % (title, len(rows)))
        for r in rows:
            print("  %s  [%s]  %s" % (safe(r.get("time", ""), 25), safe(r.get("page", "") or "-", 40), safe(r.get("question", ""))))
            if r.get("answer"):
                print("      -> " + safe(r.get("answer", "")))

    section("Didn't know", [r for r in records if r.get("status") == "didnt_know"])
    section('"No" votes', [r for r in records if r.get("help") == "no"])
    section("Possible bugs", [r for r in records if r.get("possible_bug")])
    section("Errors and daily limit", [r for r in records if r.get("status") in ("error", "daily_limit")])

    guided = [r for r in records if r.get("guide_recipe") or r.get("guide_outcome")]
    if guided:
        outcomes = collections.Counter(r.get("guide_outcome") or "offered" for r in guided)
        print("\nGuided runs: %d  (finished %d, stopped %d, stuck %d, declined %d, offered %d)" % (
            len(guided),
            outcomes.get("finished", 0),
            outcomes.get("stopped", 0),
            outcomes.get("stuck", 0),
            outcomes.get("declined", 0),
            outcomes.get("offered", 0),
        ))
        stuck = [r for r in guided if r.get("guide_outcome") == "stuck"]
        if stuck:
            print("  Stuck steps:")
            for st, n in collections.Counter((r.get("guide_recipe") or "-") + " @ " + (r.get("guide_step") or "-") for r in stuck).most_common(10):
                print("    %4d  %s" % (n, safe(st, 60)))

    print("\nMost common pages:")
    for page, n in collections.Counter(r.get("page") or "-" for r in records).most_common(10):
        print("  %4d  %s" % (n, safe(page, 60)))
    print("\nMost common topics (words in questions):")
    for word, n in topics(records):
        print("  %4d  %s" % (n, safe(word, 40)))


def main():
    ap = argparse.ArgumentParser(description="Report on answers box usage records.")
    ap.add_argument("start", help="day, YYYY-MM-DD (SAST)")
    ap.add_argument("end", nargs="?", help="last day, YYYY-MM-DD (default: start)")
    ap.add_argument("--json", action="store_true", help="print the records as JSON instead of a report")
    ap.add_argument("--local-dir", help="read records from a local folder instead of S3 (for testing)")
    a = ap.parse_args()
    try:
        start = dt.date.fromisoformat(a.start)
        end = dt.date.fromisoformat(a.end) if a.end else start
    except ValueError:
        sys.exit("dates must be YYYY-MM-DD")
    if end < start:
        sys.exit("end date is before start date")
    try:
        records = load(start, end, a.local_dir)
    except AWSError as e:
        sys.exit(str(e))
    if a.json:
        for r in records:
            print(json.dumps(r, ensure_ascii=False))
        return
    report(records, start, end)


if __name__ == "__main__":
    main()
