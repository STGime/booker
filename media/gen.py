"""Runs fal.ai jobs for marketing media (not part of the product).

Reads media/jobs/current.json: {"jobs":[{"id","endpoint","args"}], "schemas":[endpoint,...]}.
Writes out/<id>.* (downloaded files) and out/results.json (fal responses,
including file URLs for later jobs). The key comes from FAL_KEY and is never
printed."""
import json, os, sys, time, urllib.request, urllib.error, pathlib

KEY = os.environ["FAL_KEY"]
OUT = pathlib.Path("out"); OUT.mkdir(exist_ok=True)
H = {"Authorization": f"Key {KEY}", "Content-Type": "application/json"}

def req(method, url, body=None):
    r = urllib.request.Request(url, method=method, headers=H,
                               data=json.dumps(body).encode() if body is not None else None)
    try:
        with urllib.request.urlopen(r, timeout=120) as f:
            return json.loads(f.read() or b"{}")
    except urllib.error.HTTPError as e:
        return {"_error": e.code, "_body": e.read().decode()[:2000]}

def run(endpoint, args):
    sub = req("POST", f"https://queue.fal.run/{endpoint}", args)
    if "_error" in sub:
        return sub
    status_url, resp_url = sub["status_url"], sub["response_url"]
    for _ in range(360):
        st = req("GET", status_url)
        if st.get("status") == "COMPLETED":
            return req("GET", resp_url)
        if "_error" in st:
            return st
        time.sleep(5)
    return {"_error": "timeout"}

def files(obj, path=""):
    if isinstance(obj, dict):
        if isinstance(obj.get("url"), str) and obj["url"].startswith("http"):
            yield path, obj["url"]
        for k, v in obj.items():
            yield from files(v, f"{path}.{k}" if path else k)
    elif isinstance(obj, list):
        for i, v in enumerate(obj):
            yield from files(v, f"{path}[{i}]")

spec = json.load(open("media/jobs/current.json"))
results = {}
for ep in spec.get("schemas", []):
    r = urllib.request.Request(f"https://fal.ai/api/openapi/queue/openapi.json?endpoint_id={ep}")
    try:
        data = urllib.request.urlopen(r, timeout=60).read()
        (OUT / ("schema-" + ep.replace("/", "_") + ".json")).write_bytes(data)
    except Exception as e:
        print("schema", ep, "failed:", e)
for job in spec["jobs"]:
    t = time.time()
    res = run(job["endpoint"], job["args"])
    results[job["id"]] = res
    n = 0
    for p, url in files(res):
        ext = url.split("?")[0].rsplit(".", 1)[-1][:5]
        name = f"{job['id']}{'-' + str(n) if n else ''}.{ext}"
        urllib.request.urlretrieve(url, OUT / name)
        n += 1
    print(job["id"], "error" if "_error" in res else "ok", f"{time.time()-t:.0f}s", n, "file(s)")
    if "_error" in res:
        print("  ", json.dumps(res)[:500])
json.dump(results, open(OUT / "results.json", "w"), indent=1, ensure_ascii=False)
