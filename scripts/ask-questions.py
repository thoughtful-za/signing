#!/usr/bin/env python3
"""Run the beginner question set against the answers box.

Usage:
  python3 scripts/ask-questions.py --base http://127.0.0.1:8088

The API must be running with SIGNING_GEMINI_API_KEY set, otherwise it answers
"not available" and the run stops. Results go to docs/ask/results-<time>.json
and a short summary is printed. Checks are keyword checks, so read the answers
too: a pass means the expected words were present, not that the answer is good.
Question text is not logged by the server, but this script saves the answers.
"""
import argparse, json, os, sys, time, urllib.request, http.cookiejar, datetime

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="http://127.0.0.1:8088")
    ap.add_argument("--delay", type=float, default=1.0, help="seconds between questions, to stay under the per-IP limit")
    ap.add_argument("--only", default="", help="comma separated ids")
    a = ap.parse_args()
    base = a.base.rstrip("/")
    jar = http.cookiejar.CookieJar()
    op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))

    st = json.load(op.open(base + "/api/v1/ask", timeout=20))
    print("status:", st)
    if st.get("status") not in ("ok", "available", "ready"):
        print("The answers service is not available. Set SIGNING_GEMINI_API_KEY on the API and try again.")
        sys.exit(2)
    csrf = json.load(op.open(base + "/api/v1/auth/csrf", timeout=20)).get("csrf", "")

    qs = json.load(open(os.path.join(ROOT, "docs/ask/questions.json")))
    if a.only:
        ids = {int(x) for x in a.only.split(",")}
        qs = [q for q in qs if q["id"] in ids]
    results, passed = [], 0
    for q in qs:
        body = json.dumps({"question": q["q"], "page": "/features"}).encode()
        req = urllib.request.Request(base + "/api/v1/ask", data=body, method="POST",
                                     headers={"Content-Type": "application/json", "X-CSRF-Token": csrf})
        t0 = time.time()
        try:
            r = op.open(req, timeout=40)
            out = json.load(r)
            code = r.status
        except urllib.error.HTTPError as e:
            code = e.code
            try:
                out = json.load(e)
            except Exception:
                out = {}
        ms = int((time.time() - t0) * 1000)
        ans = out.get("answer", "") or ""
        low = ans.lower()
        problems = []
        if code != 200 or not ans:
            problems.append(f"http {code} status {out.get('status')}")
        if q.get("must_any") and not any(m.lower() in low for m in q["must_any"]):
            problems.append("missing any of: " + ", ".join(q["must_any"]))
        for m in q.get("must_not", []):
            if m.lower() in low:
                problems.append("contains: " + m)
        if "\u2014" in ans:
            problems.append("em dash")
        ok = not problems
        passed += ok
        results.append({"id": q["id"], "cat": q["cat"], "q": q["q"], "answer": ans, "ms": ms, "ok": ok, "problems": problems})
        print(f"{'PASS' if ok else 'FAIL'} {q['id']:>2} [{q['cat']}] {q['q']}  ({ms} ms)" + ("" if ok else "  -> " + "; ".join(problems)))
        time.sleep(a.delay)
    stamp = datetime.datetime.now().strftime("%Y%m%d-%H%M")
    path = os.path.join(ROOT, f"docs/ask/results-{stamp}.json")
    json.dump(results, open(path, "w"), indent=2, ensure_ascii=False)
    times = sorted(r["ms"] for r in results)
    if times:
        print(f"{passed}/{len(results)} passed. median {times[len(times)//2]} ms, slowest {times[-1]} ms. Saved {path}")

if __name__ == "__main__":
    main()
