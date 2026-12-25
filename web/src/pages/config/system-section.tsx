import type {
  SystemUpgradeReleaseApiItem,
  SystemUpgradeVersionApiData,
} from "@/api/types";
import type { Dispatch, SetStateAction } from "react";

import { siteConfig } from "@/config/site";
import { SectionKey } from "@/pages/config/items";
import { ConfigSection, Field, SubHeading } from "@/pages/config/section";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Spinner } from "@/shadcn-bridge/heroui/spinner";
import { formatVersion } from "@/utils/version-update";

export function SystemSection({
  sectionProps,
  systemSummary,
  storageSummary,
  standalone,
  systemUpgradeLoading,
  systemUpgradeInfo,
  systemUpgradeReleasesMatchChannel,
  systemUpgradeReleases,
  systemUpgradeExecuting,
  systemUpgradeSelectedVersion,
  setSystemUpgradeSelectedVersion,
  systemUpgradeChecking,
  handleCheckSystemUpgrade,
  canTriggerSystemUpgrade,
  handleOpenSystemUpgradeModal,
}: {
  sectionProps: (key: SectionKey) => { id: SectionKey; changed: boolean };
  systemSummary: string;
  storageSummary: string;
  standalone: boolean | undefined;
  systemUpgradeLoading: boolean;
  systemUpgradeInfo: SystemUpgradeVersionApiData | null;
  systemUpgradeReleasesMatchChannel: boolean;
  systemUpgradeReleases: SystemUpgradeReleaseApiItem[];
  systemUpgradeExecuting: boolean;
  systemUpgradeSelectedVersion: string;
  setSystemUpgradeSelectedVersion: Dispatch<SetStateAction<string>>;
  systemUpgradeChecking: boolean;
  handleCheckSystemUpgrade: () => Promise<boolean>;
  canTriggerSystemUpgrade: boolean;
  handleOpenSystemUpgradeModal: () => Promise<void>;
}) {
  return (
    <ConfigSection
      {...sectionProps("system")}
      summary={systemSummary}
      title="系统与升级"
    >
      <Field inline help="后端数据库占用空间，仅供参考" label="数据库占用">
        <span className="text-sm font-medium">{storageSummary}</span>
      </Field>

      <SubHeading>{standalone ? "版本与更新" : "面板自升级"}</SubHeading>
      {systemUpgradeLoading ? (
        <div className="flex items-center gap-2 text-sm text-default-500">
          <Spinner size="sm" />
          正在加载升级状态...
        </div>
      ) : (
        <>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-sm">
            <dt className="text-default-500">当前版本</dt>
            <dd>
              {systemUpgradeInfo?.currentVersion
                ? formatVersion(systemUpgradeInfo.currentVersion)
                : "未获取到版本信息"}
            </dd>
            <dt className="text-default-500">最新正式版</dt>
            <dd>
              {systemUpgradeInfo?.latestVersion || "未获取到可用版本"}
              {!systemUpgradeInfo?.latestVersion &&
                systemUpgradeInfo?.reason && (
                  <p className="break-all text-xs text-default-500">
                    {systemUpgradeInfo.reason}
                  </p>
                )}
            </dd>
            {!standalone && (
              <>
                <dt className="text-default-500">升级能力</dt>
                <dd>
                  {systemUpgradeInfo?.capability.capable
                    ? "可升级"
                    : "当前不可升级"}
                </dd>
                <dt className="text-default-500">部署目录</dt>
                <dd className="break-all">
                  {systemUpgradeInfo?.capability.deployDir ||
                    "未获取到部署目录"}
                </dd>
                <dt className="text-default-500">后端容器</dt>
                <dd className="break-all">
                  {systemUpgradeInfo?.capability.backendContainer ||
                    "未获取到容器信息"}
                </dd>
              </>
            )}
          </dl>

          {standalone && (
            <p className="text-sm text-default-500">
              {systemUpgradeInfo?.capability.reasons[0]}
            </p>
          )}
          {!standalone && !systemUpgradeInfo?.capability.capable && (
            <div className="rounded-lg border border-warning-200 bg-warning-50 px-3 py-2 text-warning-800 dark:border-warning-900/40 dark:bg-warning-950/30 dark:text-warning-300">
              <p className="text-xs font-medium">当前无法升级</p>
              <ul className="mt-1 list-disc space-y-1 pl-4 text-xs">
                {(systemUpgradeInfo?.capability.reasons?.length
                  ? systemUpgradeInfo.capability.reasons
                  : ["暂未获取到不可升级原因"]
                ).map((reason) => (
                  <li key={reason}>{reason}</li>
                ))}
              </ul>
            </div>
          )}

          {!standalone && (
            <Field help="留空则升级到当前通道的最新版本" label="目标版本">
              <Select
                aria-label="目标版本"
                isDisabled={
                  !systemUpgradeReleasesMatchChannel ||
                  systemUpgradeReleases.length === 0 ||
                  systemUpgradeExecuting
                }
                placeholder={
                  systemUpgradeReleasesMatchChannel &&
                  systemUpgradeReleases.length > 0
                    ? "留空时自动选择最新版本"
                    : "请先检查当前通道更新"
                }
                selectedKeys={
                  systemUpgradeSelectedVersion
                    ? [systemUpgradeSelectedVersion]
                    : []
                }
                size="sm"
                variant="bordered"
                onSelectionChange={(keys) => {
                  const selected = Array.from(keys)[0] as string | undefined;

                  setSystemUpgradeSelectedVersion(selected || "");
                }}
              >
                {(systemUpgradeReleasesMatchChannel
                  ? systemUpgradeReleases
                  : []
                ).map((release) => (
                  <SelectItem
                    key={release.version}
                    description={release.publishedAt || "暂无发布时间"}
                  >
                    {release.name || release.version}
                  </SelectItem>
                ))}
              </Select>
            </Field>
          )}
        </>
      )}

      <div className="flex justify-end gap-2 border-t border-divider pt-3">
        <Button
          isLoading={systemUpgradeChecking}
          size="sm"
          variant="flat"
          onPress={handleCheckSystemUpgrade}
        >
          检查更新
        </Button>
        {standalone ? (
          <a
            className="px-2 py-1.5 text-sm font-medium text-primary"
            href={`${siteConfig.github_repo}/releases/latest`}
            rel="noreferrer"
            target="_blank"
          >
            下载正式版
          </a>
        ) : (
          <Button
            color="primary"
            isDisabled={!canTriggerSystemUpgrade}
            isLoading={systemUpgradeExecuting}
            size="sm"
            onPress={handleOpenSystemUpgradeModal}
          >
            立即升级
          </Button>
        )}
      </div>
    </ConfigSection>
  );
}
