#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
# Patterns are assembled so this checker itself stays clean.
p1="pay""ment"
p2="in""voice"
p3="in""voicing"
p4="F""NB"
p5="bill""ing"
p6="f""ee"
p7="pric""ing"
p8="stag""ing"
if grep -RIniE "${p1}|${p2}|${p3}|${p4}|${p5}|${p6}|${p7}|${p8}" \
  --exclude-dir=.git --exclude-dir=node_modules --exclude-dir=dist --exclude=go.sum . ; then
  echo "Launch copy check failed."
  exit 1
fi
echo "Launch copy check passed."
