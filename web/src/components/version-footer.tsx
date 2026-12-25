import { useEffect, useState } from "react";

import { getSystemUpgradeVersion } from "@/api";
import { DEFAULT_APP_NAME, siteConfig, useBrandValue } from "@/config/site";
import { isAdmin } from "@/utils/auth";
import { formatVersion } from "@/utils/version-update";

interface VersionFooterProps {
  version: string;
  containerClassName?: string;
  versionClassName?: string;
  poweredClassName?: string;
  updateBadgeClassName?: string;
}

export function VersionFooter({
  version,
  containerClassName,
  versionClassName,
  poweredClassName,
  updateBadgeClassName,
}: VersionFooterProps) {
  const hideBrand = useBrandValue("hide_footer_brand");
  const [update, setUpdate] = useState("");

  useEffect(() => {
    // Only for those who can upgrade. The panel asks GitHub: a request from
    // here would name this project to anyone looking at the page's traffic.
    if (!/^v?\d/i.test(version) || !isAdmin()) return;

    let active = true;

    getSystemUpgradeVersion()
      .then(({ code, data }) => {
        if (active && code === 0) {
          setUpdate(data?.hasUpdate ? data.latestVersion : "");
        }
      })
      .catch(() => undefined);

    return () => {
      active = false;
    };
  }, [version]);

  return (
    <div className={containerClassName}>
      <p className={versionClassName}>
        {formatVersion(version)}
        {update && (
          <span
            className={updateBadgeClassName}
            role="status"
            title={`有新版本 ${update}`}
          >
            可升级 {update}
          </span>
        )}
      </p>
      {!hideBrand && (
        <p className={poweredClassName}>
          由{" "}
          <a
            className="text-gray-500 dark:text-gray-400 hover:text-gray-600 dark:hover:text-gray-300 transition-colors"
            href={siteConfig.github_repo}
            rel="noopener noreferrer"
            target="_blank"
          >
            {DEFAULT_APP_NAME}
          </a>{" "}
          提供支持
        </p>
      )}
    </div>
  );
}
