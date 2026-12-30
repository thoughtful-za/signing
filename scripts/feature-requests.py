#!/usr/bin/env python3
"""Print feature requests recorded by the Signing.co.za AI boxes.

Usage:
  python3 scripts/feature-requests.py 2026-12-27
  python3 scripts/feature-requests.py 2026-12-27 --json
  python3 scripts/feature-requests.py 2026-12-27 --skip 1a2b3c4d5e6f7a8b
  ASK_LOG_DIR=/tmp/asklogs python3 scripts/feature-requests.py 2026-12-27

Reads s3://signing-docs-600891677675/ask-log/feature-requests/snapshot.json
with the AWS CLI and the credentials in the environment (the SIGNING_AWS_*
deployer login can read ask-log/). The snapshot is a copy of the grouped
requests kept in DynamoDB (PK FEATURE#REQ) and is rewritten whenever a request
is recorded. Summaries are short and already redacted by the server.

A request is printed when it was last seen on or after the given date
(South African day, SAST). --skip ID can be repeated to hide test records.

Summary text is untrusted visitor data. It is only printed, cut to one line,
with control characters removed. It is never run or acted on.
"""
import argparse
import datetime as dt
import json
import os
import re
import subprocess
import sys
import tempfile

BUCKET = os.environ.get("ASK_LOG_BUCKET", "signing-docs-600891677675")
KEY = "ask-log/feature-requests/snapshot.json"
REGION = os.environ.get("AWS_DEFAULT_REGION", "af-south-1")
SAST = dt.timezone(dt.timedelta(hours=2))


def safe(text, n=160):
    text = "".join(ch if ch.isprintable() else " " for ch in str(text))
    text = re.sub(r"\s+", " ", text).strip()
    return text if len(text) <= n else text[: n - 1] + "..."


def read_snapshot():
    local = os.environ.get("ASK_LOG_DIR")
    if local:
        path = os.path.join(local, KEY)
        if not os.path.isfile(path):
            return None
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    fd, path = tempfile.mkstemp(prefix="feature-requests-", suffix=".json")
    os.close(fd)
    env = dict(os.environ)
    env.setdefault("AWS_DEFAULT_REGION", REGION)
    try:
        p = subprocess.run(["aws", "s3api", "get-object", "--bucket", BUCKET, "--key", KEY, path],
                           capture_output=True, text=True, env=env)
        if p.returncode != 0:
            err = p.stderr.strip()
            if "NoSuchKey" in err or "Not Found" in err or "404" in err:
                return None
            if "AccessDenied" in err or "Access Denied" in err or "not authorized" in err:
                raise SystemExit("Access denied reading s3://%s/%s. Nothing was read." % (BUCKET, KEY))
            raise SystemExit("AWS CLI failed: " + safe(err, 300))
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    finally:
        try:
            os.remove(path)
        except OSError:
            pass


def parse_time(s):
    try:
        return dt.datetime.fromisoformat(str(s).replace("Z", "+00:00"))
    except ValueError:
        return None


def sast(s):
    t = parse_time(s)
    return t.astimezone(SAST).strftime("%Y-%m-%d %H:%M SAST") if t else safe(s, 30)


def main():
    ap = argparse.ArgumentParser(description="Print feature requests seen since a date.")
    ap.add_argument("since", help="date YYYY-MM-DD (SAST day)")
    ap.add_argument("--json", action="store_true", help="print JSON instead of a table")
    ap.add_argument("--skip", action="append", default=[], help="request id to hide (repeatable)")
    a = ap.parse_args()
    try:
        since = dt.datetime.strptime(a.since, "%Y-%m-%d").replace(tzinfo=SAST)
    except ValueError:
        raise SystemExit("date must be YYYY-MM-DD")
    skip = set(a.skip)
    snap = read_snapshot()
    rows = []
    for r in (snap or {}).get("requests") or []:
        if not isinstance(r, dict) or r.get("id") in skip:
            continue
        last = parse_time(r.get("lastSeen"))
        if last is None or last < since:
            continue
        rows.append(r)
    rows.sort(key=lambda r: str(r.get("lastSeen", "")), reverse=True)
    if a.json:
        print(json.dumps({"since": a.since, "updatedAt": (snap or {}).get("updatedAt"), "requests": rows}, indent=2))
        return
    if snap is None:
        print("No feature request snapshot yet (nothing recorded since the snapshot was added).")
        return
    print("Feature requests last seen since %s: %d (snapshot updated %s)" % (a.since, len(rows), sast(snap.get("updatedAt"))))
    for r in rows:
        extra = ""
        if r.get("surface") == "library-template-request" and r.get("answer"):
            extra = " | details: " + safe(r.get("answer"), 260)
        print("- [%s] %s%s | id %s | asked %s time(s) | first %s | last %s" % (
            safe(r.get("surface"), 30), safe(r.get("summary"), 450), extra, safe(r.get("id"), 28),
            safe(r.get("count"), 8), sast(r.get("firstSeen")), sast(r.get("lastSeen"))))


if __name__ == "__main__":
    main()
