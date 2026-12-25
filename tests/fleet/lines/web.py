"""A page of the panel in a headless Chrome with its own new profile: with Web(stack) as w: w.open('/relay'); w.click('隧道'); print(w.text())"""

import json, os, subprocess, time
from stack import F

H = os.path.dirname(os.path.abspath(__file__))


class Web:
    def __init__(self, s, port=None):
        self.s = s
        self.port = port or 9340 + s.n

    def __enter__(self):
        self.p = subprocess.Popen(["node", H + "/page.mjs", f"{F}/chrome-{self.s.n}", str(self.port)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        assert json.loads(self.p.stdout.readline()).get("ready")
        r = self.s.raw("user/login", {"username": "admin", "password": json.load(open(self.s.dir + "/logins.json"))["admin"], "captchaId": ""})["data"]
        self.do("goto", url=self.s.base + "/favicon.svg")
        self.js(
            f"localStorage.setItem('token',{json.dumps(r['token'])});localStorage.setItem('role_id',{json.dumps(str(r.get('role_id', 0)))});localStorage.setItem('name',{json.dumps(r.get('name', 'admin'))});localStorage.setItem('admin','true');"
        )
        return self

    def __exit__(self, *a):
        try:
            self.p.stdin.write('{"op":"quit"}\n')
            self.p.stdin.flush()
            self.p.wait(10)
        except Exception:
            self.p.kill()

    def do(self, op, **k):
        self.p.stdin.write(json.dumps({"op": op, **k}) + "\n")
        self.p.stdin.flush()
        return json.loads(self.p.stdout.readline())

    def open(self, path, wait=1800):
        return self.do("goto", url=self.s.base + path, wait=wait)

    def js(self, code):
        r = self.do("js", js=code)
        return r.get("value", r.get("error"))

    def click(self, text=None, **k):
        r = self.do("click", **({"text": text} if text is not None else {}), **k)
        return r.get("value", r.get("error"))

    def fill(self, label, text, **k):
        r = self.do("fill", label=label, text=text, **k)
        return r.get("value", r.get("error"))

    def key(self, k):
        self.do("key", key=k)

    def text(self, sel="body"):
        return self.js(f"const e=[...document.querySelectorAll({json.dumps(sel)})].pop(); return e?e.innerText:''") or ""

    def toast(self):
        return self.js(
            "return [...document.querySelectorAll('[role=status],.go3958317564,[data-sonner-toast]')].map(e=>e.innerText).filter(Boolean).join(' | ')"
        )

    def shot(self, name):
        return self.do("shot", file=f"{F}/{self.s.n}/{name}.png").get("value")

    def log(self):
        return self.do("log").get("value")

    def select(self, option, nth=0, label=None):
        """Chooses an option in a native select that offers it (the nth such select, or the one whose label contains the text)."""
        return self.js(
            f"""const O={json.dumps(option)},L={json.dumps(label)}; const n=(s)=>(s||'').replace(/\\s+/g,' ').trim(); let m=[...document.querySelectorAll('select')].filter(e=>e.getBoundingClientRect().width>0&&[...e.options].some(o=>n(o.text).includes(O)));
          if(L) m=m.filter(e=>{{let p=e,i=0; while(p&&i++<4){{ if(n(p.innerText).replace(n(e.innerText),'').includes(L)) return true; p=p.parentElement }} return false}});
          const e=m[{nth}]; if(!e) return null; const o=[...e.options].find(o=>n(o.text).includes(O)); const set=Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype,'value').set; set.call(e,o.value); e.dispatchEvent(new Event('change',{{bubbles:true}})); await new Promise(r=>setTimeout(r,250)); return n(o.text)"""
        )

    def pick(self, placeholder, *names):
        """Opens a multiple choice list, ticks the names and closes it."""
        a = self.click(placeholder)
        time.sleep(0.3)
        r = [self.click(n, sel="[role=listbox] label,[role=listbox] [role=option],[role=listbox] span,[role=listbox] div") for n in names]
        self.click(sel="[role=dialog] h2")
        return a, r
