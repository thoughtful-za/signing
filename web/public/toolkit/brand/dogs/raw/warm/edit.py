import os, sys, json, base64, uuid, urllib.request
src, out = sys.argv[1], sys.argv[2]
prompt = sys.argv[3]
b = uuid.uuid4().hex
fields = {"model":"gpt-image-2.5-flare","prompt":prompt,"size":"1024x1024","background":"transparent","output_format":"png","quality":"high","n":"1"}
body = b""
for k,v in fields.items():
    body += f"--{b}\r\nContent-Disposition: form-data; name=\"{k}\"\r\n\r\n{v}\r\n".encode()
body += f"--{b}\r\nContent-Disposition: form-data; name=\"image[]\"; filename=\"in.png\"\r\nContent-Type: image/png\r\n\r\n".encode() + open(src,'rb').read() + b"\r\n"
body += f"--{b}--\r\n".encode()
req = urllib.request.Request("https://api.openai.com/v1/images/edits", data=body, headers={"Authorization":"Bearer "+os.environ["PARKER_OPENAI_API_KEY"], "Content-Type":"multipart/form-data; boundary="+b})
try:
    resp = json.load(urllib.request.urlopen(req, timeout=600))
except urllib.error.HTTPError as e:
    print("HTTP", e.code, e.read().decode()[:800]); sys.exit(1)
open(out,'wb').write(base64.b64decode(resp["data"][0]["b64_json"])); print("saved", out)
