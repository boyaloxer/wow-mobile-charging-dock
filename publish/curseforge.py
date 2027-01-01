# Copyright (C) 2026 boyaloxer
# SPDX-License-Identifier: GPL-2.0-only
"""Uploads to CurseForge what apps.json calls ready and isn't there yet. Run by the Publish button (.github/workflows/publish.yml).
The token comes from the secret CF_API_TOKEN and is never printed."""
import io, json, os, re, subprocess, sys, tempfile, urllib.error, urllib.request, uuid
HERE = os.path.dirname(os.path.abspath(__file__)); FILE = os.path.join(HERE, "apps.json")
API = os.environ.get("CF_BASE", "https://wow.curseforge.com") + "/api/"; REPOS = os.environ.get("REPOS", "https://github.com/boyaloxer/")
TOKEN = os.environ.get("CF_API_TOKEN", "").strip(); GAME = "1.60.1"
LEFT = re.compile(r"^(docs/|tools/|art/|examples/|\.)|(^|/)\.git") # not for players

def ask(path, body=None, kind=None):
    r = urllib.request.Request(API + path, data=body, headers={"X-Api-Token": TOKEN, "User-Agent": "wow-mobile-publish", **({"Content-Type": kind} if kind else {})})
    try:
        with urllib.request.urlopen(r, timeout=120) as a: return json.load(a)
    except urllib.error.HTTPError as e:
        sys.exit("CurseForge doesn't accept the token. Make a new one and save it as CF_API_TOKEN." if e.code in (401, 403) else f"CurseForge answered {e.code}: " + e.read(400).decode("utf-8", "replace").replace(TOKEN, "[token]"))

def pack(folder, app, to):
    d = os.path.join(to, folder); git = lambda *a: subprocess.run(["git", *a], check=True, capture_output=True, text=True).stdout
    git("clone", "-q", "--depth", "1", REPOS + app["repo"], d)
    got = re.search(r"^## Version:\s*(\S+)", open(os.path.join(d, folder + ".toc"), encoding="utf-8").read(), re.M)[1]
    if got != app["ready"]: sys.exit(f"{folder}: {app['ready']} is called ready, but the repository has {got}")
    files = [f for f in git("-C", d, "ls-files").splitlines() if not LEFT.search(f)]; out = os.path.join(to, f"{folder}-{got}.zip")
    git("-C", d, "archive", "--format=zip", f"--prefix={folder}/", "-o", out, "HEAD", *files)
    return out

def upload(app, file, version):
    b = uuid.uuid4().hex; meta = {"changelog": app["changes"] or "See the project's page.", "changelogType": "markdown", "displayName": os.path.basename(file), "gameVersions": [version], "releaseType": "release"}
    body = (f'--{b}\r\nContent-Disposition: form-data; name="metadata"\r\n\r\n{json.dumps(meta)}\r\n--{b}\r\nContent-Disposition: form-data; name="file"; filename="{os.path.basename(file)}"\r\nContent-Type: application/zip\r\n\r\n').encode() + open(file, "rb").read() + f"\r\n--{b}--\r\n".encode()
    return ask(f"projects/{app['project']}/upload-file", body, "multipart/form-data; boundary=" + b)["id"]

apps = json.load(open(FILE)); todo = [k for k, a in apps.items() if a["ready"] != a["on_curseforge"]]
if not todo: print("CurseForge has everything that is ready."); sys.exit()
if not TOKEN: print("::warning::Not on CurseForge yet: " + ", ".join(f"{k} {apps[k]['ready']}" for k in todo) + ". The secret CF_API_TOKEN is missing."); sys.exit()
version = [v["id"] for v in ask("game/versions") if v["name"] == GAME]
if len(version) != 1: sys.exit(f"CurseForge knows {len(version)} versions of the game called {GAME}")
with tempfile.TemporaryDirectory() as t:
    for k in todo:
        file = pack(k, apps[k], t); n = upload(apps[k], file, version[0]); apps[k]["on_curseforge"] = apps[k]["ready"]
        w = max(map(len, apps)) + 3; open(FILE, "w").write("{\n" + ",\n".join(f"  {json.dumps(x) + ':':<{w}} {json.dumps(a)}" for x, a in apps.items()) + "\n}\n") # at once: a later one may fail
        print(f"Uploaded {os.path.basename(file)} (file {n})")
