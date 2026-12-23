import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import toast from "react-hot-toast";
import { Turnstile } from "@marsidev/react-turnstile";
import { ArrowRight, KeyRound, Moon, Sun } from "lucide-react";

import { Input } from "@/shadcn-bridge/heroui/input";
import { Button } from "@/shadcn-bridge/heroui/button";
import {
  APP_TITLE,
  DEFAULT_APP_NAME,
  siteConfig,
  useBrandValue,
} from "@/config/site";
import { VersionFooter } from "@/components/version-footer";
import { BrandLogo } from "@/components/brand-logo";
import { useThemeContext } from "@/themes/context";
import {
  login,
  LoginData,
  checkCaptcha,
  getPublicConfigByName,
  getPasskeyStatus,
  beginPasskeyLogin,
  finishPasskeyLogin,
  getGithubStatus,
  getLoginMethods,
  beginGithubLogin,
} from "@/api";
import { writeLoginSession } from "@/utils/session";
import { getPasskey } from "@/utils/passkey";
import { githubCallbackUrl, goToGithub } from "@/utils/github-login";
import { useWebViewMode } from "@/hooks/useWebViewMode";

interface LoginForm {
  username: string;
  password: string;
  captchaId: string;
}

export default function IndexPage() {
  const [form, setForm] = useState<LoginForm>({
    username: "",
    password: "",
    captchaId: "",
  });
  const [loading, setLoading] = useState(false);
  const [errors, setErrors] = useState<Partial<LoginForm>>({});
  const [showCaptcha, setShowCaptcha] = useState(false);
  const [siteKey, setSiteKey] = useState("");
  const [passkeyEnabled, setPasskeyEnabled] = useState(false);
  const [githubEnabled, setGithubEnabled] = useState(false);
  const statusPageEnabled = useBrandValue("status_page_enabled");
  // null until known, so the password form does not flash in and out.
  const [passwordAllowed, setPasswordAllowed] = useState<boolean | null>(null);
  const navigate = useNavigate();
  const isWebView = useWebViewMode();
  const appName = useBrandValue("name");
  const { activeTheme, effectiveMode, setMode } = useThemeContext();

  // The app's WebView can't come back from GitHub, so no button there.
  useEffect(() => {
    if (isWebView) return;
    getGithubStatus()
      .then((res) => setGithubEnabled(res.code === 0 && res.data.enabled))
      .catch(() => setGithubEnabled(false));
  }, [isWebView]);

  useEffect(() => {
    getLoginMethods()
      .then((res) =>
        setPasswordAllowed(res.code !== 0 || res.data?.password !== false),
      )
      .catch(() => setPasswordAllowed(true));
  }, []);

  const handleGithubLogin = async () => {
    setLoading(true);
    try {
      const res = await beginGithubLogin(githubCallbackUrl());

      if (res.code !== 0) {
        toast.error(res.msg || "无法使用 GitHub 登录");
        setLoading(false);

        return;
      }
      goToGithub("login", res.data.url);
    } catch {
      toast.error("无法使用 GitHub 登录");
      setLoading(false);
    }
  };

  useEffect(() => {
    if (
      window.isSecureContext &&
      typeof window.PublicKeyCredential !== "undefined"
    ) {
      getPasskeyStatus()
        .then((res) => setPasskeyEnabled(res.code === 0 && res.data.enabled))
        .catch(() => setPasskeyEnabled(false));
    }
  }, []);

  const handlePasskeyLogin = async () => {
    setLoading(true);
    try {
      const begin = await beginPasskeyLogin();

      if (begin.code !== 0) {
        toast.error(begin.msg || "无法使用通行证密钥登录");

        return;
      }
      const credential = await getPasskey(begin.data.options);
      const result = await finishPasskeyLogin(begin.data.sessionId, credential);

      if (result.code !== 0) {
        toast.error(result.msg || "通行证密钥登录失败");

        return;
      }
      writeLoginSession(result.data);
      toast.success("登录成功");
      navigate(
        result.data.requirePasswordChange ? "/change-password" : "/dashboard",
      );
    } catch {
      toast.error("通行证密钥登录已取消或失败");
    } finally {
      setLoading(false);
    }
  };

  // 验证表单
  const validateForm = (): boolean => {
    const newErrors: Partial<LoginForm> = {};

    if (!form.username.trim()) {
      newErrors.username = "请输入用户名";
    }

    if (!form.password.trim()) {
      newErrors.password = "请输入密码";
    } else if (form.password.length < 6) {
      newErrors.password = "密码长度至少6位";
    }

    setErrors(newErrors);

    return Object.keys(newErrors).length === 0;
  };

  // 处理输入变化
  const handleInputChange = (field: keyof LoginForm, value: string) => {
    setForm((prev) => ({ ...prev, [field]: value }));
    // 清除该字段的错误
    if (errors[field]) {
      setErrors((prev) => ({ ...prev, [field]: undefined }));
    }
  };

  // 执行登录请求
  const performLogin = async (captchaToken?: string) => {
    try {
      const finalCaptchaId =
        typeof captchaToken === "string" && captchaToken.trim()
          ? captchaToken
          : form.captchaId;

      const loginData: LoginData = {
        username: form.username.trim(),
        password: form.password,
        captchaId: finalCaptchaId,
      };

      const response = await login(loginData);

      if (response.code !== 0) {
        toast.error(response.msg || "登录失败");
        if (showCaptcha) {
          setForm((prev) => ({ ...prev, captchaId: "" }));
        }

        return;
      }

      // 检查是否需要强制修改密码
      if (response.data.requirePasswordChange) {
        writeLoginSession(response.data);
        toast.success("检测到默认密码，即将跳转到修改密码页面");
        navigate("/change-password");

        return;
      }

      // 保存登录信息
      writeLoginSession(response.data);

      // 登录成功
      toast.success("登录成功");
      navigate(
        response.data.role_id === 2 ? "/my-subscriptions" : "/dashboard",
      );
    } catch {
      toast.error("网络错误，请稍后重试");
    } finally {
      setLoading(false);
    }
  };

  const handleLogin = async () => {
    if (!validateForm()) return;

    setLoading(true);

    try {
      // 先检查是否需要验证码
      const checkResponse = await checkCaptcha();

      if (checkResponse.code !== 0) {
        toast.error("检查验证码状态失败，请重试" + checkResponse.msg);
        setLoading(false);

        return;
      }

      // 根据返回值决定是否显示验证码
      if (checkResponse.data === 0) {
        await performLogin();
      } else {
        const configResp = await getPublicConfigByName("cloudflare_site_key");

        if (configResp.code === 0 && configResp.data && configResp.data.value) {
          setSiteKey(configResp.data.value);
          setShowCaptcha(true);
        } else {
          toast.error("未配置Cloudflare Site Key，请联系管理员");
          setLoading(false);
        }
      }
    } catch (error) {
      toast.error("网络错误，请稍后重试" + error);
      setLoading(false);
    }
  };

  const handleKeyPress = (e: React.KeyboardEvent) => {
    if (e.key === "Enter" && !loading) {
      handleLogin();
    }
  };

  const displayTitle = appName === DEFAULT_APP_NAME ? APP_TITLE : appName;

  return (
    <div className="bg-mesh-gradient relative min-h-dvh w-full overflow-hidden">
      <div className="grid min-h-dvh w-full lg:grid-cols-[1.15fr_1fr]">
        {/* 左侧：东方青瓷品牌画布 */}
        <section className="qz-login-art qz-hero relative flex flex-col justify-between overflow-hidden border-b border-divider px-6 py-8 lg:border-b-0 lg:border-r lg:px-14 lg:py-12">
          <svg
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 h-full w-full opacity-45"
            preserveAspectRatio="none"
            viewBox="0 0 600 700"
          >
            <path
              d="M-40 520 C 120 440, 260 610, 440 510 S 600 450, 660 520"
              fill="none"
              opacity="0.28"
              stroke="var(--primary)"
              strokeWidth="1.2"
            />
            <path
              d="M-40 565 C 140 485, 280 655, 460 555 S 610 495, 660 565"
              fill="none"
              opacity="0.2"
              stroke="var(--primary)"
              strokeWidth="1"
            />
            <path
              d="M-40 610 C 150 530, 300 690, 480 600 S 620 540, 660 610"
              fill="none"
              opacity="0.14"
              stroke="var(--primary)"
              strokeWidth="0.9"
            />
            <circle
              cx="510"
              cy="110"
              fill="none"
              opacity="0.14"
              r="140"
              stroke="var(--primary)"
              strokeWidth="0.9"
            />
            <circle
              cx="510"
              cy="110"
              fill="none"
              opacity="0.09"
              r="200"
              stroke="var(--primary)"
              strokeWidth="0.8"
            />
          </svg>

          <div className="relative z-10 flex items-center justify-between gap-3">
            <div className="flex items-center gap-3">
              <BrandLogo className="size-9 shrink-0 object-contain" size={36} />
              <div>
                <div className="text-[17px] font-bold tracking-wide text-foreground">
                  {displayTitle}
                </div>
              </div>
            </div>
          </div>

          <div className="relative z-10 my-6 max-w-lg lg:my-0">
            <h1 className="text-2xl font-bold leading-snug tracking-tight text-foreground sm:text-3xl lg:text-[34px]">
              轻舟过万山
            </h1>
            <p className="mt-3 max-w-sm text-sm leading-relaxed text-default-600">
              共享节点，独立订阅。每条订阅都可以单独设置额度和到期时间。
            </p>
          </div>

          <div className="relative z-10 flex flex-wrap items-center justify-between gap-3 pt-2">
            {statusPageEnabled ? (
              <a
                className="inline-flex items-center gap-2 rounded-[9px] border border-border bg-content1 px-3.5 py-1.5 text-xs font-medium text-foreground shadow-2xs transition-colors hover:bg-default-100"
                href="/status/"
              >
                <span className="size-1.5 rounded-full bg-success" />
                查看服务器状态
                <ArrowRight size={13} />
              </a>
            ) : null}
            <VersionFooter
              containerClassName="text-right"
              poweredClassName="hidden"
              updateBadgeClassName="ml-1.5 text-primary"
              version={isWebView ? siteConfig.app_version : siteConfig.version}
              versionClassName="font-mono text-xs text-default-400"
            />
          </div>
        </section>

        {/* 右侧：纯净登录认证区 */}
        <section className="relative flex flex-col items-center justify-center bg-content1/95 px-6 py-10 lg:px-12">
          {!activeTheme?.fixedMode && (
            <button
              aria-label={effectiveMode === "dark" ? "浅色模式" : "深色模式"}
              className="absolute right-5 top-5 grid size-9 place-items-center rounded-[9px] text-default-500 transition-colors hover:bg-default-100 hover:text-foreground"
              title={
                effectiveMode === "dark" ? "切换到浅色青瓷" : "切换到深色墨玉"
              }
              type="button"
              onClick={() =>
                setMode(effectiveMode === "dark" ? "light" : "dark")
              }
            >
              {effectiveMode === "dark" ? (
                <Sun size={17} />
              ) : (
                <Moon size={17} />
              )}
            </button>
          )}

          <div className="w-full max-w-[376px]">
            <div className="mb-7">
              <h2 className="text-[23px] font-bold tracking-tight text-foreground">
                登录{appName}
              </h2>
            </div>

            <div className="flex flex-col gap-4">
              {passwordAllowed && (
                <>
                  <Input
                    classNames={{
                      inputWrapper:
                        "bg-background border border-input h-10 rounded-[9px] focus-within:border-primary",
                      input: "text-sm font-medium",
                    }}
                    errorMessage={errors.username}
                    isDisabled={loading}
                    isInvalid={!!errors.username}
                    label="用户名"
                    placeholder="请输入用户名"
                    value={form.username}
                    variant="bordered"
                    onChange={(e) =>
                      handleInputChange("username", e.target.value)
                    }
                    onKeyDown={handleKeyPress}
                  />

                  <Input
                    classNames={{
                      inputWrapper:
                        "bg-background border border-input h-10 rounded-[9px] focus-within:border-primary",
                      input: "text-sm font-medium tracking-wider",
                    }}
                    errorMessage={errors.password}
                    isDisabled={loading}
                    isInvalid={!!errors.password}
                    label="密码"
                    placeholder="请输入密码"
                    type="password"
                    value={form.password}
                    variant="bordered"
                    onChange={(e) =>
                      handleInputChange("password", e.target.value)
                    }
                    onKeyDown={handleKeyPress}
                  />

                  <Button
                    className="mt-1 h-[42px] rounded-[9px] text-sm font-semibold"
                    color="primary"
                    disabled={loading}
                    isLoading={loading}
                    onPress={handleLogin}
                  >
                    {loading ? (showCaptcha ? "验证中…" : "登录中…") : "登录"}
                  </Button>
                </>
              )}

              {(passkeyEnabled || githubEnabled) && passwordAllowed && (
                <div className="my-1 flex items-center gap-3 text-xs text-default-400">
                  <span className="h-px flex-1 bg-divider" />
                  <span>其他认证方式</span>
                  <span className="h-px flex-1 bg-divider" />
                </div>
              )}

              <div className="flex flex-col gap-2.5 sm:flex-row">
                {passkeyEnabled && (
                  <Button
                    className="h-10 flex-1 gap-1.5 rounded-[9px]"
                    disabled={loading}
                    startContent={<KeyRound size={15} />}
                    variant="bordered"
                    onPress={() => void handlePasskeyLogin()}
                  >
                    Passkey 登录
                  </Button>
                )}
                {githubEnabled && (
                  <Button
                    className="h-10 flex-1 rounded-[9px]"
                    color={passwordAllowed === false ? "primary" : "default"}
                    disabled={loading}
                    variant={passwordAllowed === false ? "solid" : "bordered"}
                    onPress={() => void handleGithubLogin()}
                  >
                    GitHub 登录
                  </Button>
                )}
              </div>
            </div>
          </div>

          {/* 验证码弹层 */}
          {showCaptcha && siteKey && (
            <div className="fixed inset-0 z-50 flex items-center justify-center">
              <button
                aria-label="关闭安全验证"
                className="captcha-backdrop-enter absolute inset-0 bg-black/60 backdrop-blur-sm dark:bg-black/80"
                type="button"
                onClick={() => {
                  setShowCaptcha(false);
                  setLoading(false);
                }}
              />
              <div className="qz-card relative z-50 mb-4 p-6">
                <div className="mb-4 text-center text-sm font-medium text-foreground">
                  请完成安全验证
                </div>
                <div className="flex justify-center">
                  <Turnstile
                    options={{
                      theme: effectiveMode,
                    }}
                    siteKey={siteKey}
                    onError={() => {
                      toast.error("验证失败，请刷新重试");
                      setLoading(false);
                    }}
                    onExpire={() => {
                      setForm((prev) => ({ ...prev, captchaId: "" }));
                    }}
                    onSuccess={(token) => {
                      setForm((prev) => ({ ...prev, captchaId: token }));
                      void performLogin(token);
                    }}
                  />
                </div>
              </div>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
