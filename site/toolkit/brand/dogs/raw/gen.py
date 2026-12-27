import os, sys, json, base64, urllib.request
name, prompt = sys.argv[1], sys.argv[2]
body = {"model":"gpt-image-2.5-flare","prompt":prompt,"size":"1024x1024","background":"transparent","output_format":"png","quality":"high","n":1}
req = urllib.request.Request("https://api.openai.com/v1/images/generations", data=json.dumps(body).encode(), headers={"Authorization":"Bearer "+os.environ["PARKER_OPENAI_API_KEY"], "Content-Type":"application/json"})
try:
    resp = json.load(urllib.request.urlopen(req, timeout=600))
except urllib.error.HTTPError as e:
    print("HTTP", e.code, e.read().decode()[:800]); sys.exit(1)
open(name, "wb").write(base64.b64decode(resp["data"][0]["b64_json"]))
print("saved", name)
