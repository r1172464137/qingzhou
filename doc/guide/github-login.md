# GitHub 登录（可选）

管理员可以在个人资料页绑定 GitHub 账号，之后在登录页点 **使用 GitHub 登录**。未绑定的 GitHub 账号无法登录，也不会自动注册。面板可以[关闭所有管理员的密码登录](#禁止密码登录)，成员仍使用密码登录。

## 开启

1. 打开 GitHub → **Settings** → **Developer settings** → **OAuth Apps** → **New OAuth App**：
   - **Homepage URL**：面板网址，例如 `https://panel.example.com`
   - **Authorization callback URL**：面板网址加 `/github-callback`，例如 `https://panel.example.com/github-callback`。只填这一个，登录和绑定都回到这里。填浏览器地址栏里访问面板的地址（前端地址），不是后端 API 地址；面板 **系统设置 → 安全与登录** 的说明里会直接显示应该填的地址
2. 创建后记下 **Client ID**，再点 **Generate a new client secret** 生成 **Client Secret**
3. 面板 **系统设置** → **安全与登录**：打开 **启用 GitHub 登录**，填入 Client ID 和 Client Secret，保存

Client Secret 只有管理员能看到，也不会写进 JSON 备份。

## 绑定和登录

1. 先用密码登录，进入 **更多** 页（手机端底部 **更多**，电脑上点左下角 **账户与登录**）
2. 在 **账户** 里点 **GitHub 登录**，输入当前密码，点 **去 GitHub 授权**，授权后自动回到面板，这一行会显示“已绑定 + GitHub 用户名”
3. 以后在登录页点 **使用 GitHub 登录**，GitHub 授权后直接进入面板

- 面板账号只能绑定一个 GitHub 账号
- 解绑同样在个人资料页，需要输入当前密码
- 面板只读取 GitHub 账号的 ID 和用户名，不申请任何仓库或邮箱权限

## 禁止密码登录

开启 GitHub 登录后，在 **系统设置 → 安全与登录** 打开 **禁止管理员使用密码登录**。这个开关对所有管理员生效。只要还有启用的成员，登录页就会保留密码表单。

- 开启前，每位启用的管理员都要在个人资料页绑定 GitHub。
- 开启后，管理员只能用 GitHub 或通行证密钥登录。要新建管理员，请先恢复管理员密码登录。
- 关闭 GitHub 登录，或者 Client ID / Secret 被清空时，密码登录会自动恢复，登录页重新显示账号密码
- 开关打开期间不能解绑 GitHub
- 手机 App 里不能用 GitHub 登录，关闭密码登录后管理员只能用通行证密钥登录。

GitHub 访问不了、OAuth App 配错等原因导致登录不了时，在面板服务器上执行下面的命令，重新开启密码登录（无需重启面板）：

```bash
docker compose exec backend /app/paneld enable-password-login
```

不是用 Docker 部署时，在后端所在机器上，用和面板相同的环境变量（`DB_TYPE`、`DB_PATH` 或 `DATABASE_URL`）运行 `paneld enable-password-login`。

## 注意

- 手机 App（WebView）里不显示 GitHub 登录入口，请在浏览器里使用
- GitHub 提示 “redirect_uri 与此应用程序无关” 时，是 OAuth App 的 callback URL 和面板发出的地址对不上：协议、域名、端口要完全一致，路径是 `/github-callback`。面板换了域名时也要同步修改
- 后端需要能访问 `github.com` 和 `api.github.com`；面板在访问不了 GitHub 的网络里时无法使用此功能
- 授权过程中的临时状态保存在后端内存里，有效期 10 分钟，后端重启后需要重新点一次
- 面板的 JSON 导出不包含 GitHub 绑定，用 JSON 导入迁移后需要重新绑定
