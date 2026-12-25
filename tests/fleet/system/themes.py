"""Builds theme packages, good and broken ones, into a folder."""

import io, json, os, sys, tarfile, gzip

FORM = [
    {"key": "headline", "type": "string", "label": "标题文字", "default": "欢迎", "help": "显示在顶部"},
    {"type": "title", "label": "外观"},
    {
        "key": "view",
        "type": "select",
        "label": "默认视图",
        "default": "card",
        "options": [{"value": "card", "label": "卡片"}, {"value": "list", "label": "列表"}],
    },
    {"key": "opacity", "type": "number", "label": "卡片透明度", "default": 90, "min": 0, "max": 100},
    {"key": "dark", "type": "boolean", "label": "默认深色", "default": False},
    {"key": "footer", "type": "text", "label": "页脚说明", "default": ""},
    {"key": "opacity", "type": "number", "label": "重复的键", "default": 1},
    {"key": "odd", "type": "colour", "label": "未知类型", "default": "#fff"},
    {"key": "badsel", "type": "select", "label": "默认值不在选项里", "default": "x", "options": [{"value": "a"}]},
    {"type": "title", "label": "空的标题"},
]
INDEX = '<!doctype html><html><head><meta charset="utf-8"><title>Lumina VERSION</title><script src="/status/assets/app.js" defer></script></head><body><h1 id="h">Lumina VERSION</h1><pre id="o"></pre></body></html>'
APP = "Promise.all([fetch('/api/v1/public/status').then(r=>r.json()),fetch('/api/v1/public/status/theme-config').then(r=>r.json())]).then(([s,c])=>{document.getElementById('o').textContent=JSON.stringify({nodes:s.data.nodes.length,config:c.data})})"


def manifest(**k):
    m = {
        "name": "Lumina",
        "short": "lumina",
        "description": "测试主题",
        "version": "1.0.0",
        "author": "Example",
        "url": "https://github.com/example/qz-lumina",
        "qingzhouApi": 1,
        "config": FORM,
    }
    m.update(k)
    return {a: b for a, b in m.items() if b is not None}


def pack(path, files, links=(), raw=()):
    with tarfile.open(path, "w:gz") as t:
        for n, d in files:
            i = tarfile.TarInfo(n)
            d = d if isinstance(d, bytes) else d.encode()
            i.size = len(d)
            i.mode = 0o644
            t.addfile(i, io.BytesIO(d))
        for n, to, kind in links:
            i = tarfile.TarInfo(n)
            i.type = kind
            i.linkname = to
            t.addfile(i)


def build(D, png):
    os.makedirs(D, exist_ok=True)
    v = lambda x: [("dist/index.html", INDEX.replace("VERSION", x)), ("dist/assets/app.js", APP)]
    J = lambda **k: ("theme.json", json.dumps(manifest(**k), ensure_ascii=False))
    pack(f"{D}/good.tar.gz", [J(), ("preview.png", png), *v("1.0.0")])
    pack(f"{D}/v2.tar.gz", [J(version="2.0.0"), *v("2.0.0")])
    pack(f"{D}/other.tar.gz", [J(short="other", name="Other", url="", config=None), *v("other")])
    pack(f"{D}/dotslash.tar.gz", [("./theme.json", J(short="dotslash")[1]), *[("./" + n, d) for n, d in v("dot")]])
    pack(f"{D}/x-no-manifest.tar.gz", v("x"))
    pack(f"{D}/x-bad-json.tar.gz", [("theme.json", '{"name": '), *v("x")])
    pack(f"{D}/x-default.tar.gz", [J(short="default"), *v("x")])
    pack(f"{D}/x-capitals.tar.gz", [J(short="Lumina Plus"), *v("x")])
    pack(f"{D}/x-api2.tar.gz", [J(qingzhouApi=2), *v("x")])
    pack(f"{D}/x-no-api.tar.gz", [J(qingzhouApi=None), *v("x")])
    pack(f"{D}/x-no-name.tar.gz", [J(name=""), *v("x")])
    pack(f"{D}/x-no-index.tar.gz", [J(), ("dist/app.js", APP)])
    pack(f"{D}/x-nested.tar.gz", [("lumina/theme.json", J()[1]), *[("lumina/" + n, d) for n, d in v("x")]])
    pack(f"{D}/x-climbs.tar.gz", [J(short="climbs"), *v("x"), ("../../evil.txt", "evil")])
    pack(f"{D}/x-absolute.tar.gz", [J(short="absolute"), *v("x"), ("/tmp/evil.txt", "evil")])
    pack(f"{D}/x-symlink.tar.gz", [J(short="symlink"), *v("x")], [("dist/secret", "/data/qingzhou.db", tarfile.SYMTYPE)])
    pack(f"{D}/x-hardlink.tar.gz", [J(short="hardlink"), *v("x")], [("dist/secret", "theme.json", tarfile.LNKTYPE)])
    pack(f"{D}/x-many.tar.gz", [J(short="many"), *v("x"), *[(f"dist/f{i}", "x") for i in range(2100)]])
    pack(f"{D}/x-bigfile.tar.gz", [J(short="bigfile"), *v("x"), ("dist/big", b"\0" * (9 << 20))])
    open(f"{D}/x-not-gzip.tar.gz", "wb").write(b"hello world" * 100)
    open(f"{D}/x-empty.tar.gz", "wb").close()
    g = open(f"{D}/good.tar.gz", "rb").read()
    open(f"{D}/x-cut.tar.gz", "wb").write(g[: len(g) // 2])
    open(f"{D}/x-zip.tar.gz", "wb").write(b"PK\x03\x04" + b"\0" * 200)
    open(f"{D}/x-33mb.tar.gz", "wb").write(gzip.compress(os.urandom(33 << 20), 0))


if __name__ == "__main__":
    build(sys.argv[1], open(sys.argv[2], "rb").read())
