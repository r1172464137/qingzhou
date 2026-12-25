import type { GithubTokenStatus } from "@/api";

import { useEffect, useState } from "react";
import toast from "react-hot-toast";

import { getGithubTokenStatus, saveGithubToken } from "@/api";
import { Field } from "@/pages/config/section";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Input } from "@/shadcn-bridge/heroui/input";

/** The token being typed is kept by the page, which asks before it is lost. */
export function GithubToken({
  token,
  onChange,
}: {
  token: string;
  onChange: (token: string) => void;
}) {
  const [status, setStatus] = useState<GithubTokenStatus | null>(null);
  const [saving, setSaving] = useState(false);

  const load = async () => {
    const res = await getGithubTokenStatus();

    if (res.code === 0 && res.data) setStatus(res.data);
  };

  useEffect(() => {
    void load();
  }, []);

  const save = async (clear: boolean) => {
    if (!clear && !token.trim()) {
      toast.error("请填写令牌");

      return;
    }
    setSaving(true);
    try {
      const res = await saveGithubToken(
        clear ? { clear: true } : { token: token.trim() },
      );

      if (res.code !== 0) {
        toast.error(res.msg || "保存失败");

        return;
      }
      toast.success(clear ? "已清除令牌" : "令牌已保存");
      onChange("");
      await load();
    } finally {
      setSaving(false);
    }
  };

  return (
    <Field
      help={
        <>
          面板检查内核版本、读取{status ? ` ${status.repo} ` : "发布仓库"}
          的更新时使用。私有镜像还需要 read:packages 权限。令牌保存后不再显示。
          面板中转只提供公开文件，私有 Agent 安装包需自行分发。
        </>
      }
      label="GitHub 令牌"
    >
      <div className="flex flex-wrap items-center gap-2">
        <Input
          autoComplete="off"
          className="min-w-0 flex-1"
          placeholder={
            status?.set
              ? "已设置，填写新令牌可替换"
              : status?.fromEnv
                ? "正在使用环境变量 GITHUB_TOKEN"
                : "ghp_… 或 github_pat_…"
          }
          type="password"
          value={token}
          variant="bordered"
          onChange={(e) => onChange(e.target.value)}
        />
        <Button
          color="primary"
          isLoading={saving}
          size="sm"
          onPress={() => void save(false)}
        >
          保存令牌
        </Button>
        {status?.set && (
          <Button
            isDisabled={saving}
            size="sm"
            variant="bordered"
            onPress={() => void save(true)}
          >
            清除
          </Button>
        )}
      </div>
    </Field>
  );
}
