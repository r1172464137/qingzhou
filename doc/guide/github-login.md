# GitHub 登录（可选）

管理员可以在「账号与登录」绑定 GitHub 账号，之后在登录页点 **GitHub 登录**。未绑定的 GitHub 账号无法登录，也不会自动注册。面板可以[关闭所有管理员的密码登录](#禁止密码登录)，成员仍使用密码登录。

## 开启

1. 打开 GitHub → **Settings** → **Developer settings** → **OAuth Apps** → **New OAuth App**：
   - **Homepage URL**：面板网址，例如 `https://panel.example.com`
   - **Authorization callback URL**：面板网址加 `/github-callback`，例如 `https://panel.example.com/github-callback`。只填这一个，登录和绑定都回到这里。填浏览器地址栏里访问面板的地址（前端地址），不是后端 API 地址；面板 **系统设置 → 安全与登录** 的说明里会直接显示应该填的地址
2. 创建后记下 **Client ID**，再点 **Generate a new client secret** 生成 **Client Secret**
3. 面板 **系统设置** → **安全与登录**：打开 **启用 GitHub 登录**，填入 Client ID 和 Client Secret，保存

Client Secret 只有管理员能看到，也不会写进 JSON 备份。

## 绑定和登录

1. 管理员先用密码登录。电脑上点右上角的用户名，手机上点 **全部 → 账号与登录**。
2. 点 **GitHub 登录**，输入当前密码，点 **去 GitHub 授权**，授权后自动回到面板，这一行会显示“已绑定 + GitHub 用户名”
3. 以后在登录页点 **GitHub 登录**，GitHub 授权后直接进入面板

- 面板账号只能绑定一个 GitHub 账号
- 解绑同样在「账号与登录」，需要输入当前密码
- 面板只读取 GitHub 账号的 ID 和用户名，不申请任何仓库或邮箱权限

## 禁止密码登录

开启 GitHub 登录后，在 **系统设置 → 安全与登录** 打开 **禁止管理员使用密码登录**。这个开关对所有管理员生效。只要还有启用的成员，登录页就会保留密码表单。

- 开启前，每位启用的管理员都要在「账号与登录」绑定 GitHub。
- 开启后，管理员只能用 GitHub 或通行证密钥登录。要新建管理员或重新启用尚未绑定 GitHub 的管理员，请先恢复管理员密码登录。
- 关闭 GitHub 登录，或者 Client ID / Secret 被清空时，密码登录会自动恢复，登录页重新显示账号密码
- 开关打开期间不能解绑 GitHub
- 手机 App 里不能用 GitHub 登录，关闭密码登录后管理员只能用通行证密钥登录。

### 恢复管理员密码登录

如果 GitHub 无法访问或授权配置有误，或者人机验证填错密钥、加载不出来，请在面板服务器上按部署方式执行一条命令。命令会恢复密码登录并关闭人机验证，无需重启面板。

| 部署方式 | 命令 |
| --- | --- |
| Docker 单容器 | `docker exec qingzhou /app/qingzhou enable-password-login` |
| Docker 双容器，在原部署目录执行 | `docker compose exec backend /app/paneld enable-password-login` |
| Linux 单文件 | `./qingzhou enable-password-login` |
| 独立后端 | `./paneld enable-password-login` |

如果改过容器名，请替换命令里的 `qingzhou`。直接运行程序时，使用面板原来的工作目录和数据库配置（`DB_TYPE`、`DB_PATH` 或 `DATABASE_URL`）。
