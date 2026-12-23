<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from "vue";
import { useData, withBase } from "vitepress";
import CommandBlock from "./CommandBlock.vue";

const { theme } = useData<{ release: string }>();
const version = theme.value.release;
const release = "https://github.com/r1172464137/qingzhou/releases";
const download = `${release}/download/${version}/`;
const panelName = version === "0.1.1" ? "qingzhou-allinone" : "qingzhou";
const image = `ghcr.io/r1172464137/${panelName}:latest`;
const run = `docker run -d --name qingzhou --restart unless-stopped \\
  -p 6365:6365 -v qingzhou-data:/app/data \\
  ${image}`;
const compose = `curl -fL -o panel_install.sh ${release}/latest/download/panel_install.sh && bash panel_install.sh`;
const inspect = "docker ps --format '{{.Image}}  {{.Names}}'";
const tasks = [
  ["docker", "安装面板"],
  ["upgrade", "升级面板"],
  ["connect", "准备节点"],
  ["member", "领取订阅"],
] as const;
const methods = [
  ["docker", "Docker 单容器", "手动更新镜像", "拉取新镜像", "M3 7l9-5 9 5v10l-9 5-9-5ZM3 7l9 5 9-5M12 12v10M7.5 4.5l9 5"],
  ["linux", "Linux 单文件", "免装 Docker", "替换程序", "M5 3h9l5 5v13H5ZM14 3v6h5M9 13h6M9 17h4"],
  ["compose", "双容器", "支持面板内升级", "在面板内升级", "m2 7 10-5 10 5-10 5ZM2 12l10 5 10-5M2 17l10 5 10-5"],
] as const;

type Method = typeof methods[number][0] | "split";
type Step = Method | "upgrade" | `upgrade-${Method}` | "connect" | "host" | "member";
const step = ref<Step>("docker");
const guide = ref<HTMLElement>();
const arch = ref("amd64");
const single = computed(() => `${panelName}-${version}-linux-${arch.value}.tar.gz`);
const packages = computed(() => [
  `qingzhou-frontend-${version}.zip`,
  `qingzhou-backend-${version}-linux-${arch.value}.tar.gz`,
]);
const task = computed(() => {
  if (step.value.startsWith("upgrade")) return "upgrade";
  if (step.value === "connect" || step.value === "host") return "connect";
  if (step.value === "member") return "member";
  return "docker";
});
const isUpgrade = computed(() => task.value === "upgrade");
const method = computed(() => step.value.replace("upgrade-", ""));
const sections = new Map<string, Step>([
  [encodeURIComponent("一体版"), "docker"], [encodeURIComponent("单独下载前端和后端"), "split"],
  [encodeURIComponent("双容器安装"), "compose"], [encodeURIComponent("一键安装"), "compose"],
  [encodeURIComponent("访问面板"), "compose"], [encodeURIComponent("维护菜单"), "compose"], [encodeURIComponent("下一步"), "connect"],
]);
for (const key of ["docker", "linux", "compose", "split"] as const) {
  sections.set(key, key);
  sections.set(`upgrade-${key}`, `upgrade-${key}`);
}
for (const key of ["upgrade", "connect", "host", "member"] as const) sections.set(key, key);

function followHash() {
  const selected = sections.get(location.hash.slice(1));
  step.value = selected ?? "docker";
  if (selected && guide.value!.getBoundingClientRect().top < 0) {
    guide.value!.scrollIntoView({ block: "start" });
  }
}

function select(next: Step) {
  location.hash = next;
}

onMounted(() => {
  followHash();
  window.addEventListener("hashchange", followHash);
});
onUnmounted(() => window.removeEventListener("hashchange", followHash));
</script>

<template>
  <section ref="guide" class="guide vp-raw" aria-label="青舟使用指南">
    <div class="line guide-title">
      <h1>青舟使用指南</h1>
      <a :href="release + '/tag/' + version">下载 {{ version }} ↗</a>
    </div>
    <div class="tasks" role="group" aria-label="选择任务">
      <button v-for="[id, title] in tasks" :key="id" :aria-pressed="task === id" @click="select(id)">
        {{ title }}
      </button>
    </div>

    <template v-if="task === 'docker' || isUpgrade">
      <div v-if="method === 'split'" class="line">
        <h2>{{ isUpgrade ? "一起更新前后端" : "前后端分开部署" }}</h2>
        <button @click="select(isUpgrade ? 'upgrade' : 'docker')">返回{{ isUpgrade ? "升级" : "安装" }}方式</button>
      </div>
      <div v-else class="methods" role="group" aria-label="部署方式">
        <button v-for="[id, title, note, update, icon] in methods" :key="id"
                :aria-pressed="method === id" @click="select(isUpgrade ? `upgrade-${id}` : id)">
          <strong>
            <svg aria-hidden="true" width="19" height="19" viewBox="0 0 24 24" fill="none"
                 stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round">
              <path :d="method === id ? 'm4 12 5 5L20 6' : icon" />
            </svg>
            {{ title }}
          </strong>
          <small>{{ isUpgrade ? update : note }}</small>
        </button>
      </div>
    </template>

    <template v-if="task === 'docker'">
      <template v-if="method === 'docker'">
        <h2>在面板主机上运行</h2>
        <p>准备一台装有 Docker 的 Linux 主机。镜像自动匹配 AMD64 或 ARM64。</p>
        <CommandBlock :command="run" />
        <p class="note"><code>latest</code> 跟随正式版。升级时拉取新镜像，保留 <code>qingzhou-data</code> 卷重建容器。</p>
      </template>
      <template v-if="method === 'compose'">
        <h2>安装双容器版</h2>
        <p>准备好 Docker 和 Docker Compose，运行脚本后选择「1. 安装面板」。</p>
        <CommandBlock :command="compose" />
        <p>前端默认端口为 6366，后端为 6365。端口可自定，已占用时脚本会建议空闲端口。</p>
        <details>
          <summary>部署目录和维护菜单</summary>
          <p>默认安装到 <code>/opt/qingzhou-panel</code>。需要自定目录时，在运行命令前设置 <code>export PANEL_DEPLOY_DIR=/path</code>。脚本会检测 IPv6 支持。</p>
          <p>再次运行面板脚本可以更新、卸载或<a :href="withBase('/guide/postgresql')">迁移到 PostgreSQL</a>。</p>
        </details>
      </template>
      <template v-if="method === 'linux' || method === 'split'">
        <h2 v-if="method === 'linux'">下载 Linux 版青舟</h2>
        <p v-else>选择同一版的前端静态文件和后端程序。单独运行 <code>./paneld</code> 只提供 API 和状态页。</p>
        <div class="architecture" role="group" aria-label="处理器架构">
          <button v-for="id in ['amd64', 'arm64']" :key="id" :aria-pressed="arch === id"
                  @click="arch = id">{{ id.toUpperCase() }}</button>
        </div>
        <p class="note"><code>uname -m</code> 显示 x86_64 选 AMD64，aarch64 选 ARM64。</p>
        <a v-for="name in method === 'linux' ? [single] : packages" :key="name" class="asset" :href="download + name">
          {{ name }} <span aria-hidden="true">↓</span>
        </a>
        <details>
          <summary>校验下载文件</summary>
          <p>把 <a :href="download + 'SHA256SUMS'">SHA256SUMS</a> 放入下载目录，确认已下载的每个文件都通过校验。</p>
          <CommandBlock command="sha256sum --ignore-missing -c SHA256SUMS" />
        </details>
        <template v-if="method === 'linux'">
          <p>在固定目录解压、运行。</p>
          <CommandBlock :key="single" :command="`tar -xzf ${single}\n./qingzhou`" />
        </template>
        <template v-else>
          <p>在同一目录解压后端，将前端解压到 <code>web/</code>，由 Go 直接托管界面。</p>
          <CommandBlock :key="arch" :command="`tar -xzf ${packages[1]}\nunzip ${packages[0]} -d web\nQINGZHOU_WEB_DIR=./web ./paneld`" />
          <p class="note">自行托管静态文件时，将同域的 <code>/api/</code>、<code>/flow/</code>、<code>/status/</code>、<code>/system-info</code> 和 <code>/error</code> 转发到后端，保留 WebSocket 升级请求。</p>
        </template>
        <p class="note">数据默认在启动目录的 <code>data/</code>，日志输出到终端。可用 <code>SERVER_ADDR</code> 更改监听地址。</p>
      </template>

      <aside>
        <strong>首次登录</strong>
        <p>打开 <code>http://服务器IP:{{ method === "compose" ? 6366 : 6365 }}</code>{{ method === "compose" ? "，端口以安装时设置的前端端口为准" : "" }}。初始用户名和密码都是 <code>admin_user</code>。按提示修改用户名和密码，重新登录。</p>
      </aside>
      <div class="line">
        <a v-if="method === 'split'" :href="release + '/tag/' + version">查看发布页</a>
        <button v-else @click="select('split')">单独下载前后端</button>
        <button @click="select('connect')">下一步，准备节点 →</button>
      </div>
    </template>

    <template v-if="isUpgrade">
      <template v-if="step === 'upgrade'">
        <h2>我装的是哪一种？</h2>
        <p>端口可以自定义。在面板主机上核对容器使用的镜像。</p>
        <CommandBlock :command="inspect" />
        <ul class="identify">
          <li>镜像名为 <code>qingzhou</code> 或 <code>qingzhou-allinone</code><button @click="select('upgrade-docker')">按单容器升级 →</button></li>
          <li>脚本安装，使用 <code>qingzhou-panel-frontend</code> 和 <code>qingzhou-panel-backend</code><button @click="select('upgrade-compose')">按双容器升级 →</button></li>
          <li>直接运行 <code>./qingzhou</code><button @click="select('upgrade-linux')">按单文件升级 →</button></li>
          <li>单独运行 <code>./paneld</code> 并提供前端文件<button @click="select('upgrade-split')">更新前后端 →</button></li>
        </ul>
      </template>
      <template v-if="method === 'docker'">
        <h2>保留原数据卷，更新单容器</h2>
        <p>先<a :href="withBase('/guide/backup')">备份面板</a>，核对原容器的端口、环境变量和挂载。在面板主机上拉取目标版本。</p>
        <CommandBlock :command="'docker pull ' + image" />
        <p>沿用原配置重建容器，把原数据卷挂回 <code>/app/data</code>。如果原命令固定了 <code>:0.1.1</code>，请把运行命令也换成刚拉取的 <code>:latest</code> 或指定版本。</p>
        <details>
          <summary>默认安装的重建命令</summary>
          <p>仅适用于容器名、端口、环境变量和挂载都未改过的默认安装。拉取成功后替换容器，保留原卷。</p>
          <CommandBlock :command="'docker stop qingzhou && docker rm qingzhou &&\n' + run" />
        </details>
      </template>
      <template v-if="method === 'compose'">
        <h2>从面板内升级双容器</h2>
        <ol>
          <li>备份数据，保留部署目录中的 <code>.env</code>、<code>docker-compose.yml</code> 和原有数据卷。</li>
          <li>打开「系统设置 → 系统与升级 → 面板自升级」，点「检查更新」。确认版本后点「立即升级」。</li>
          <li>服务重启后用原地址登录，核对用户、节点和订阅。</li>
        </ol>
        <details>
          <summary>改用脚本升级</summary>
          <p>在原部署目录中运行脚本，选择「2. 更新面板」。</p>
          <CommandBlock :command="compose" />
        </details>
      </template>
      <template v-if="method === 'linux' || method === 'split'">
        <h2 v-if="method === 'linux'">替换青舟程序</h2>
        <ol>
          <li>备份数据和原程序。从<a :href="release + '/latest'">发布页</a>下载对应架构的{{ method === "linux" ? "单文件包" : "同版后端包和前端 ZIP" }}并校验。</li>
          <li>停止进程，替换 <code>{{ method === "linux" ? "qingzhou" : "paneld" }}</code>{{ method === "split" ? " 和静态文件" : "" }}，保留 <code>data/</code> 和原来的服务配置。</li>
          <li>从原目录按原参数重启，核对界面版本、用户和订阅。</li>
        </ol>
      </template>
      <div v-if="step !== 'upgrade'" class="line">
        <button @click="select('upgrade')">重新判断安装方式</button>
        <button v-if="method !== 'split'" @click="select('upgrade-split')">分开部署的升级方法</button>
        <a v-else :href="release + '/latest'">查看发布页</a>
      </div>
      <aside>
        <strong>服务器上的 Agent</strong>
        <p>先升级面板。若发布说明要求同步更新 Agent，再到「服务器管理」选择服务器，点「升级 Agent」。<a :href="withBase('/guide/upgrade')">查看升级说明</a></p>
      </aside>
    </template>

    <template v-if="task === 'connect'">
      <div class="architecture" role="group" aria-label="节点来源">
        <button :aria-pressed="step === 'connect'" @click="select('connect')">已有节点</button>
        <button :aria-pressed="step === 'host'" @click="select('host')">自己搭建</button>
      </div>
      <template v-if="step === 'connect'">
        <ol>
          <li>到「节点管理 → 更多 → 导入节点」，粘贴分享链接、订阅地址，或选择配置文件。</li>
          <li>核对名称并<a :href="withBase('/guide/import')">导入节点</a>。无需另装 Agent。</li>
        </ol>
        <p class="note">导入节点沿用原凭据。青舟无法单独撤销已下发的节点凭据，也无法按成员分流或独立计量。</p>
      </template>
      <template v-else>
        <ol>
          <li>在「系统设置 → 基本」填写目标服务器能访问的「面板后端地址」，格式为 <code>主机:端口</code>，默认端口为 6365。</li>
          <li>在「服务器管理」新建服务器，点「安装命令」，复制专属命令，在目标主机上以 root 执行。等待服务器上线。</li>
          <li>到「服务器管理 → 内核」安装所需内核，再到「节点管理」新建入站并下发。需要中转时再添加中转机。</li>
        </ol>
        <a :href="withBase('/guide/agent')">接入服务器的详细步骤</a>
      </template>
      <h2>开通成员订阅</h2>
      <ol>
        <li>到「订阅管理 → 节点组」选好要分发的节点。</li>
        <li>在「用户管理」新建账号。点用户名，选择「添加订阅」，选用刚建的节点组。管理员自用时直接选择本人。</li>
        <li>把面板地址和账号交给成员。每位成员可领取多条订阅。</li>
      </ol>
      <p v-if="step === 'host'" class="note">到「策略管理」分配出口。只有能识别成员的托管入口支持按人分流。</p>
      <div class="line">
        <a :href="withBase('/guide/subscription-users')">管理用户与订阅</a>
        <button @click="select('member')">成员如何领取 →</button>
      </div>
    </template>

    <template v-if="task === 'member'">
      <aside>
        <strong>有成员账号就能领取，无需安装面板</strong>
        <p>打开管理员发给你的面板地址。公开状态页 <code>/status/</code> 只展示运行状态。</p>
      </aside>
      <h2>我的订阅</h2>
      <ol>
        <li>登录后会直接进入「我的订阅」。有多条同名订阅时，核对编号和到期时间。</li>
        <li>选择要用的订阅，复制链接或扫码<a :href="withBase('/guide/subscription#导入到客户端')">导入客户端</a>。订阅里已经包含分配给你的节点。</li>
        <li>在这里查看用量和有效期。如果还没有订阅，请联系管理员分配。</li>
      </ol>
      <details>
        <summary>管理员如何给自己开通？</summary>
        <p>到「用户管理」选择自己的账号，点「添加订阅」。也可以在「订阅管理」里查看自己的订阅。</p>
      </details>
    </template>
  </section>
  <slot v-if="task === 'docker'" />
</template>

<style scoped>
.guide {
  scroll-margin-top: 112px;
  color: var(--vp-c-text-1);
  line-height: 1.8;
  margin-bottom: 36px;
  overflow-wrap: anywhere;
}
h1, h2, strong, summary { font-weight: 600; }
.guide h1 { font-size: clamp(22px, 3.8vw, 28px); letter-spacing: -0.035em; }
.guide h2 { font-size: 20px; margin: 26px 0 10px; border-top: none; padding-top: 0; }
p, ol, ul { margin: 12px 0; }
ol { list-style: decimal; padding-left: 1.45em; }
li { padding: 4px 0 4px 4px; }
li::marker { color: var(--vp-c-brand-1); font-weight: 600; }
code {
  padding: 2px 5px;
  background: var(--vp-c-default-soft);
  border-radius: 4px;
  font: .9em var(--vp-font-family-mono);
}
button, a { font-weight: 500; color: var(--vp-c-brand-1); }
button:hover, a:hover { color: var(--vp-c-brand-2); }
button:focus-visible, a:focus-visible, summary:focus-visible {
  outline: 2px solid var(--vp-c-brand-1);
  outline-offset: 2px;
}
p a, li a { text-decoration: underline; text-underline-offset: 3px; }
.line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 4px 14px;
  flex-wrap: wrap;
  margin: 16px 0;
}
.line h2 { margin: 0; }
.line button, .line a, .identify button {
  min-height: 44px;
  display: inline-flex;
  align-items: center;
  font-size: 14px;
}
.guide-title { margin-top: 0; }
.tasks, .methods {
  display: grid;
  gap: 8px;
}
.tasks {
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 2px;
  background: var(--vp-c-bg-soft);
  border-radius: 12px;
  padding: 4px;
}
.tasks button, .architecture button {
  min-height: 44px;
  font-size: 14px;
  line-height: 1.45;
  border-radius: 9px;
  color: var(--vp-c-text-2);
}
.tasks button[aria-pressed=true], .architecture button[aria-pressed=true] {
  color: var(--vp-c-brand-1);
  font-weight: 600;
  background: var(--vp-c-bg);
  box-shadow: 0 1px 4px #1029251a;
}
.methods { grid-template-columns: repeat(3, minmax(0, 1fr)); margin: 20px 0; }
.methods button {
  text-align: left;
  padding: 15px 12px;
  color: inherit;
  border: 1px solid var(--vp-c-divider);
  border-radius: 12px;
}
.methods button:hover, .methods button[aria-pressed=true] { border-color: var(--vp-c-brand-1); }
.methods button[aria-pressed=true] { color: var(--vp-c-brand-1); background: var(--vp-c-brand-soft); }
.methods strong { display: flex; align-items: center; gap: 7px; font-size: 15px; }
.methods svg { flex: 0 0 auto; }
.methods small, .note { font-size: 14px; color: var(--vp-c-text-2); }
.methods small { display: block; margin-top: 4px; }
.architecture {
  display: inline-flex;
  margin-top: 16px;
  padding: 3px;
  background: var(--vp-c-bg-soft);
  border-radius: 10px;
}
.architecture button { padding: 0 18px; }
.asset, .identify li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 0;
  border-bottom: 1px solid var(--vp-c-divider);
}
.asset { font: 14px/1.7 var(--vp-font-family-mono); }
.identify li { display: block; padding: 6px 0; font-size: 15px; }
.identify button { margin-left: 12px; }
aside {
  border-radius: 12px;
  background: var(--vp-c-brand-soft);
  padding: 16px 20px;
  margin: 22px 0 10px;
}
aside strong { color: var(--vp-c-brand-1); }
aside p { margin: 4px 0 0; font-size: 15px; }
details { margin: 12px 0; font-size: 15px; }
summary { cursor: pointer; color: var(--vp-c-brand-1); padding: 9px 0; }
@media (max-width: 560px), (min-width: 960px) and (max-width: 1020px) {
  .methods { grid-template-columns: minmax(0, 1fr); gap: 6px; margin: 14px 0; }
  .methods button { display: flex; align-items: center; justify-content: space-between; padding: 11px 12px; gap: 5px; }
  .methods small { margin: 0; text-align: right; font-size: 13px; }
  .methods strong { font-size: 14px; }
  .line { gap: 0 8px; }
  .guide .line h2 { margin: 0; }
  .line button, .line a { font-size: 13px; }
  .tasks button { font-size: 13px; }
  .identify button { display: flex; margin-left: 0; }
  .guide { font-size: 15px; }
  .guide h2 { font-size: 18px; margin: 20px 0 8px; }
  aside { padding: 14px; }
}
@media (max-width: 340px) {
  .tasks { grid-template-columns: 1fr 1fr; }
}
</style>
