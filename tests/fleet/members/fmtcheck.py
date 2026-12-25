"""Checks a client profile the way the client would at loading: it parses, names are unique, and every group, rule target and detour exists."""

import json, re, subprocess


def yaml(text):
    r = subprocess.run(
        ["ruby", "-ryaml", "-rjson", "-e", "puts JSON.generate(YAML.respond_to?(:unsafe_load) ? YAML.unsafe_load(STDIN.read) : YAML.load(STDIN.read))"],
        input=text,
        capture_output=True,
        text=True,
        env={"LANG": "en_US.UTF-8", "PATH": "/usr/bin:/bin"},
    )
    if r.returncode:
        raise ValueError(r.stderr.strip().splitlines()[0][:200])
    return json.loads(r.stdout)


def dup(names):
    return sorted({n for n in names if names.count(n) > 1})


def clash(text):
    try:
        d = yaml(text)
    except ValueError as e:
        return [f"YAML: {e}"]
    p = []
    nodes = [x["name"] for x in d.get("proxies") or []]
    groups = [x["name"] for x in d.get("proxy-groups") or []]
    known = set(nodes) | set(groups) | {"DIRECT", "REJECT", "REJECT-DROP", "PASS", "GLOBAL", "COMPATIBLE"}
    if dup(nodes + groups):
        p.append(f"names twice: {dup(nodes + groups)}")
    for g in d.get("proxy-groups") or []:
        m = g.get("proxies") or []
        bad = [x for x in m if x not in known]
        if bad:
            p.append(f'group {g["name"]} uses unknown {bad}')
        if not m and not g.get("include-all") and not g.get("include-all-proxies") and not g.get("use"):
            p.append(f'group {g["name"]} is empty')
    for x in d.get("proxies") or []:
        if x.get("dialer-proxy") and x["dialer-proxy"] not in known:
            p.append(f'dialer-proxy {x["dialer-proxy"]} unknown')
    prov = set((d.get("rule-providers") or {}))
    for r in d.get("rules") or []:
        f = r.split(",")
        t = f[1] if f[0] in ("MATCH", "FINAL") else f[2] if len(f) > 2 else ""
        if t not in known:
            p.append(f"rule {r[:80]} goes to unknown {t!r}")
        if f[0] == "RULE-SET" and f[1] not in prov:
            p.append(f"rule set {f[1]} unknown")
    for n, v in (d.get("rule-providers") or {}).items():
        if v.get("proxy") and v["proxy"] not in known:
            p.append(f'provider {n} via unknown {v["proxy"]}')
    return p


def sections(text):
    out, cur = {}, ""
    for l in text.splitlines():
        m = re.match(r"^\[(.+)\]\s*$", l.strip())
        if m:
            cur = m[1]
            out.setdefault(cur, [])
            continue
        if l.strip() and not l.strip().startswith(("#", "//")):
            out.setdefault(cur, []).append(l.strip())
    return out


def _ini(text, rules, builtin):
    s = sections(text)
    p = []
    nodes = [re.split(r"\s*=\s*", l, maxsplit=1)[0] for l in s.get("Proxy", [])]
    gl = [re.split(r"\s*=\s*", l, maxsplit=1) for l in s.get("Proxy Group", [])]
    groups = [g[0] for g in gl]
    known = set(nodes) | set(groups) | set(builtin)
    if dup(nodes + groups):
        p.append(f"names twice: {dup(nodes + groups)}")
    for name, body in gl:
        m = [x.strip().strip('"') for x in body.split(",")][1:]
        m = [x for x in m if "=" not in x]
        bad = [x for x in m if x not in known]
        if bad:
            p.append(f"group {name} uses unknown {sorted(set(bad))}")
        if not m and "include-all-proxies" not in body and "policy-path" not in body:
            p.append(f"group {name} is empty")
    for l in s.get("Proxy", []):
        for k in re.findall(r"underlying-proxy=([^,]+)", l):
            if k.strip() not in known:
                p.append(f"underlying-proxy {k} unknown")
    for sec in rules:
        for l in s.get(sec, []):
            f = [x.strip() for x in l.split(",")]
            t = (
                (re.search(r"policy=([^,]+)", l) or [None, ""])[1].strip()
                if sec == "Remote Rule"
                else f[1] if f[0] in ("FINAL", "MATCH") else f[2] if len(f) > 2 else ""
            )
            if t not in known:
                p.append(f"rule {l[:90]} goes to unknown {t!r}")
    return p


def surge(text):
    return _ini(text, ["Rule"], ["DIRECT", "REJECT", "REJECT-DROP", "REJECT-TINYGIF"])


def loon(text):
    return (
        _ini(text, ["Rule", "Remote Rule"], ["DIRECT", "REJECT"])
        if "[" in text[:3] or "[Proxy]" in text
        else [
            f"not a node line: {l[:60]}"
            for l in text.splitlines()
            if l.strip() and not re.match(r"^[^=]+=(shadowsocks|vmess|vless|trojan|Hysteria2|anytls|http|socks5|https),", l)
        ]
    )


def qx(text):
    if "[policy]" not in text:
        return [
            f"not a node line: {l[:60]}"
            for l in text.splitlines()
            if l.strip() and not re.match(r"^(shadowsocks|vmess|vless|trojan|anytls|http|socks5)=[^,]+:\d+, .*tag=", l)
        ]
    s = sections(text)
    p = []
    nodes = [re.search(r"tag=(.+)$", l)[1].strip() for l in s.get("server_local", [])]
    pol = {}
    for l in s.get("policy", []):
        b = l.split("=", 1)[1]
        m = [x.strip() for x in b.split(",")]
        pol[m[0]] = [x for x in m[1:] if "=" not in x]
    known = set(nodes) | set(pol) | {"direct", "reject", "proxy"}
    if dup(nodes + list(pol)):
        p.append(f"names twice {dup(nodes + list(pol))}")
    for n, m in pol.items():
        bad = [x for x in m if x not in known]
        if bad:
            p.append(f"policy {n} uses unknown {bad}")
    for l in s.get("filter_remote", []):
        t = re.search(r"force-policy=([^,]+)", l)
        if t and t[1].strip() not in known:
            p.append(f"filter goes to unknown {t[1]}")
    for l in s.get("filter_local", []):
        t = l.split(",")[-1 if not l.lower().startswith("final") else 1].strip()
        if t not in known and "no-resolve" not in t:
            p.append(f"filter {l} goes to unknown {t}")
    return p


CHECK = {"clash": clash, "stash": clash, "surge": surge, "loon": loon, "qx": qx}


def shadowrocket(text):
    d = text if "proxy-groups" in text else text + "\nproxy-groups: []\nrules: []\n"
    return clash(d)


CHECK["shadowrocket"] = shadowrocket
