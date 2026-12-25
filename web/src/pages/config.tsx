import type {
  SystemUpgradeCheckApiData,
  SystemUpgradeReleaseApiItem,
  SystemUpgradeVersionApiData,
} from "@/api/types";

import { useEffect, useRef, useState } from "react";
import toast from "react-hot-toast";
import { useNavigate } from "react-router-dom";

import {
  checkSystemUpgrade,
  exportBackup,
  getConfigs,
  getStorageSummary,
  getSystemUpgradeVersion,
  importBackup,
  runSystemUpgrade,
  updateConfigs,
} from "@/api";
import { AnimatedPage } from "@/components/animated-page";
import { Logo } from "@/components/icons";
import { EmptyHint, PageHeader, PageTabs } from "@/components/page-kit";
import { ThemeSettings } from "@/components/theme-settings";
import {
  DEFAULT_APP_NAME,
  DEFAULT_FAVICON,
  updateSiteConfig,
} from "@/config/site";
import {
  DEFAULT_TUNNEL_QUALITY_INTERVAL_SEC,
  MAX_TUNNEL_QUALITY_INTERVAL_SEC,
  MIN_TUNNEL_QUALITY_INTERVAL_SEC,
  parseTunnelQualityIntervalSeconds,
  TUNNEL_QUALITY_INTERVAL_CONFIG_KEY,
  validateTunnelQualityInterval,
} from "@/config/tunnel-quality";
import {
  markPageCached,
  pageCached,
  useCachedState,
} from "@/hooks/use-cached-state";
import { useLeaveGuard } from "@/hooks/use-leave-guard";
import { useH5Mode } from "@/hooks/useH5Mode";
import { BackupSection } from "@/pages/config/backup-section";
import {
  BeforeRestore,
  RestoreSummary,
  type GistDraft,
} from "@/pages/config/gist-backup";
import { GithubToken } from "@/pages/config/github-token";
import {
  BACKUP_TYPE_OPTIONS,
  BACKUP_TYPE_VALUES,
  BgImageKey,
  BRAND_FILE_ACCEPT,
  BrandPreviewKey,
  CONFIG_ITEMS,
  ConfigItem,
  DEFAULT_GITHUB_PROXY,
  describeBackground,
  isBrandPreviewKey,
  panelMirrorURL,
  SECTION_CONFIG_KEYS,
  SectionKey,
  SECTIONS,
  toBrandAssetKind,
} from "@/pages/config/items";
import { LatencySettings, latencySummary } from "@/pages/config/latency-card";
import { NotifySettings, notifySummary } from "@/pages/config/notify-card";
import {
  ConfigLayoutContext,
  ConfigSection,
  Field,
  SubHeading,
} from "@/pages/config/section";
import {
  StatusPageSettings,
  statusPageSummary,
} from "@/pages/config/status-page-card";
import { SystemSection } from "@/pages/config/system-section";
import { UpgradeModal } from "@/pages/config/upgrade-modal";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import { Input } from "@/shadcn-bridge/heroui/input";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Spinner } from "@/shadcn-bridge/heroui/spinner";
import { Switch } from "@/shadcn-bridge/heroui/switch";
import { isAdmin } from "@/utils/auth";
import {
  convertBrandAssetToPngDataURL,
  isPngDataURL,
} from "@/utils/brand-asset";
import { logoutIn } from "@/utils/logout";
import {
  formatVersion,
  getUpdateReleaseChannel,
  type UpdateReleaseChannel,
} from "@/utils/version-update";

const PAGE = "config";

export default function ConfigPage() {
  const navigate = useNavigate();
  const isH5 = useH5Mode();
  // Desktop shows one group beside the nav; a phone lists the groups and
  // opens one at a time.
  const [active, setActive] = useState<SectionKey | null>(null);
  const shown: SectionKey | null = active ?? (isH5 ? null : "basic");
  const selectSection = (key: SectionKey | null) => {
    setActive(key);
    requestAnimationFrame(() =>
      document.querySelector("main")?.scrollTo({ top: 0 }),
    );
  };
  const layout = {
    mode: isH5 ? ("stack" as const) : ("split" as const),
    active: shown,
    select: (id: string | null) => selectSection(id as SectionKey | null),
  };
  // A revisit shows the last settings at once and reads them again behind.
  const [originalConfigs, setOriginalConfigs] = useCachedState<
    Record<string, string>
  >(PAGE, "saved", {});
  // The edits too: the page starts anew when a narrow window changes to the
  // layout for phones.
  const [configs, setConfigs] = useCachedState(PAGE, "edited", originalConfigs);
  const [loading, setLoading] = useState(() => !pageCached(PAGE));
  const [loadError, setLoadError] = useState("");
  const [saving, setSaving] = useState(false);
  // Typed into the two forms with a save button of their own. Kept here, so
  // that opening another group in between does not empty them.
  const [githubToken, setGithubToken] = useCachedState(PAGE, "token", "");
  const [gistDraft, setGistDraft] = useCachedState<GistDraft>(PAGE, "gist", {});
  // A setting that was never saved is the same as an empty one.
  const isEdited = (key: string) =>
    (configs[key] ?? "") !== (originalConfigs[key] ?? "");
  const hasChanges = Object.keys({ ...originalConfigs, ...configs }).some(
    isEdited,
  );
  const tokenTyped = githubToken.trim() !== "";
  const gistEdited = Object.keys(gistDraft).length > 0;
  const guard = useLeaveGuard(hasChanges || tokenTyped || gistEdited);

  // Then nothing is unsaved, and the guard lets the user go.
  const discardEdits = () => {
    setConfigs(originalConfigs);
    setGithubToken("");
    setGistDraft({});
  };

  const [exportTypes, setExportTypes] = useState<string[]>([]);
  const [importTypes, setImportTypes] = useState<string[]>([]);
  const [exporting, setExporting] = useState(false);
  const [importing, setImporting] = useState(false);
  const [exportSelectorOpen, setExportSelectorOpen] = useState(false);
  const [importSelectorOpen, setImportSelectorOpen] = useState(false);
  const [importFileName, setImportFileName] = useState("");
  const backupFileInputRef = useRef<HTMLInputElement>(null);

  const logoFileInputRef = useRef<HTMLInputElement>(null);
  const faviconFileInputRef = useRef<HTMLInputElement>(null);
  const bgImageFileInputRefs = useRef<
    Partial<Record<BgImageKey, HTMLInputElement>>
  >({});
  const [bgImageUploading, setBgImageUploading] = useState<BgImageKey | null>(
    null,
  );

  const updateChannel: UpdateReleaseChannel = getUpdateReleaseChannel();
  const [systemUpgradeInfo, setSystemUpgradeInfo] =
    useState<SystemUpgradeVersionApiData | null>(null);
  const [systemUpgradeChecking, setSystemUpgradeChecking] = useState(false);
  const [systemUpgradeExecuting, setSystemUpgradeExecuting] = useState(false);
  const [systemUpgradeLoading, setSystemUpgradeLoading] = useState(true);
  const [systemUpgradeModalOpen, setSystemUpgradeModalOpen] = useState(false);
  const [systemUpgradeReleases, setSystemUpgradeReleases] = useState<
    SystemUpgradeReleaseApiItem[]
  >([]);
  const [systemUpgradeCheckedChannel, setSystemUpgradeCheckedChannel] =
    useState<UpdateReleaseChannel | null>(null);
  const [systemUpgradeSelectedVersion, setSystemUpgradeSelectedVersion] =
    useState("");
  const [previewLoadFailed, setPreviewLoadFailed] = useState<
    Partial<Record<BrandPreviewKey, boolean>>
  >({});
  const [brandUploading, setBrandUploading] = useState<
    Partial<Record<BrandPreviewKey, boolean>>
  >({});
  const [storageSummary, setStorageSummary] = useState("加载中...");
  const systemUpgradeReleasesMatchChannel =
    systemUpgradeCheckedChannel === updateChannel;
  const systemUpgradeHasConfirmedUpdate = Boolean(
    systemUpgradeInfo?.hasUpdate &&
      systemUpgradeReleasesMatchChannel &&
      systemUpgradeReleases.length > 0,
  );
  const canTriggerSystemUpgrade = Boolean(
    !systemUpgradeLoading &&
      !systemUpgradeChecking &&
      !systemUpgradeExecuting &&
      systemUpgradeInfo?.capability.capable !== false,
  );
  const canOpenSystemUpgradeModal = Boolean(
    systemUpgradeInfo?.capability.capable &&
      systemUpgradeHasConfirmedUpdate &&
      !systemUpgradeLoading &&
      !systemUpgradeChecking &&
      !systemUpgradeExecuting,
  );

  // 权限检查
  useEffect(() => {
    if (!isAdmin()) {
      toast.error("权限不足，只有管理员可以访问此页面");
      navigate("/dashboard", { replace: true });

      return;
    }
  }, [navigate]);

  const loadConfigs = async () => {
    const response = await getConfigs();

    setLoading(false);
    if (response.code !== 0) {
      if (!pageCached(PAGE)) setLoadError(response.msg || "加载配置出错");

      return;
    }
    setLoadError("");
    markPageCached(PAGE);
    // Probing runs unless it was switched off, which a new panel has not saved.
    const loaded = { monitor_tunnel_quality_enabled: "true", ...response.data };

    // What is being edited stays; the rest follows the server.
    setConfigs((current) => ({
      ...loaded,
      ...Object.fromEntries(
        Object.entries(current).filter(
          ([key, value]) => value !== (originalConfigs[key] ?? ""),
        ),
      ),
    }));
    setOriginalConfigs(loaded);
  };

  const loadStorageSummary = async () => {
    try {
      const response = await getStorageSummary();

      if (response.code === 0 && response.data?.databaseSizeText) {
        setStorageSummary(response.data.databaseSizeText);

        return;
      }
      setStorageSummary("获取失败");
    } catch {
      setStorageSummary("获取失败");
    }
  };

  const loadSystemUpgradeInfo = async (channel = updateChannel) => {
    setSystemUpgradeLoading(true);
    try {
      const response = await getSystemUpgradeVersion();

      if (response.code === 0 && response.data) {
        setSystemUpgradeInfo({
          ...response.data,
          channel,
          hasUpdate:
            response.data.channel === channel ? response.data.hasUpdate : false,
          latestVersion:
            response.data.channel === channel
              ? response.data.latestVersion
              : "",
        });
      } else {
        setSystemUpgradeInfo(null);
      }
    } catch {
      setSystemUpgradeInfo(null);
    } finally {
      setSystemUpgradeLoading(false);
    }
  };

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadConfigs();
      loadStorageSummary();
      void loadSystemUpgradeInfo();
    }, 100);

    return () => clearTimeout(timer);
  }, []);

  const handleCheckSystemUpgrade = async () => {
    const channel = updateChannel;

    setSystemUpgradeChecking(true);
    try {
      const response = await checkSystemUpgrade(channel);

      if (response.code === 0 && response.data) {
        const data = response.data as SystemUpgradeCheckApiData;

        setSystemUpgradeInfo(data);
        setSystemUpgradeReleases(data.releases || []);
        setSystemUpgradeCheckedChannel(channel);
        setSystemUpgradeSelectedVersion("");
        if (data.latestVersion && !data.hasUpdate) {
          toast.success("暂无更新的正式版");

          return false;
        }
        toast.success(
          data.latestVersion
            ? `已检查到最新版本 ${data.latestVersion}`
            : "未获取到可用版本",
        );

        return Boolean(
          data.capability.capable && data.hasUpdate && data.releases?.length,
        );
      } else {
        setSystemUpgradeReleases([]);
        setSystemUpgradeCheckedChannel(null);
        toast.error(response.msg || "检查更新失败");
      }
    } catch {
      setSystemUpgradeReleases([]);
      setSystemUpgradeCheckedChannel(null);
      toast.error("检查更新失败，请重试");
    } finally {
      setSystemUpgradeChecking(false);
    }

    return false;
  };

  const handleOpenSystemUpgradeModal = async () => {
    if (!canOpenSystemUpgradeModal) {
      const checked = await handleCheckSystemUpgrade();

      if (!checked) {
        return;
      }
    }
    setSystemUpgradeModalOpen(true);
  };

  const handleConfirmSystemUpgrade = async () => {
    setSystemUpgradeExecuting(true);
    try {
      const response = await runSystemUpgrade(
        systemUpgradeSelectedVersion || undefined,
        updateChannel,
      );

      if (response.code === 0 && response.data) {
        setSystemUpgradeModalOpen(false);
        setSystemUpgradeSelectedVersion("");
        toast.success("升级已开始，约 1 分钟后刷新页面", { duration: 8000 });
      } else {
        toast.error(response.msg || "面板升级失败");
      }
    } catch {
      toast.error("面板升级失败，请重试");
    } finally {
      setSystemUpgradeExecuting(false);
    }
  };

  const handleConfigChange = (key: string, value: string) => {
    setConfigs((current) => ({ ...current, [key]: value }));

    if (isBrandPreviewKey(key)) {
      setPreviewLoadFailed((prev) => ({ ...prev, [key]: false }));
    }
  };

  // 保存配置
  const handleSave = async () => {
    const intervalValue = configs[TUNNEL_QUALITY_INTERVAL_CONFIG_KEY];
    const intervalError = isEdited(TUNNEL_QUALITY_INTERVAL_CONFIG_KEY)
      ? validateTunnelQualityInterval(intervalValue || "")
      : null;

    if (intervalError) {
      toast.error(intervalError);
      selectSection("network");

      return;
    }

    setSaving(true);
    try {
      const changedKeys = Object.keys(configs).filter(isEdited);

      if (changedKeys.length === 0) return;

      const changedPayload: Record<string, string> = {};

      changedKeys.forEach((key) => {
        changedPayload[key] = configs[key] || "";
      });

      const response = await updateConfigs(changedPayload);

      if (response.code === 0) {
        toast.success("配置保存成功");

        setOriginalConfigs({ ...configs });

        if (
          changedKeys.some((key) =>
            [
              "app_name",
              "app_logo",
              "app_favicon",
              "app_bg_image",
              "app_bg_image_light",
              "app_bg_image_dark",
              "status_page_enabled",
              "hide_footer_brand",
            ].includes(key),
          )
        ) {
          await updateSiteConfig(configs);
        }

        // 触发配置更新事件，通知其他组件
        window.dispatchEvent(
          new CustomEvent("configUpdated", {
            detail: { changedKeys },
          }),
        );

        // 如果隧道质量检测配置变更，通知 tunnel-monitor-view
        if (
          changedKeys.some((key) =>
            [
              "monitor_tunnel_quality_enabled",
              TUNNEL_QUALITY_INTERVAL_CONFIG_KEY,
            ].includes(key),
          )
        ) {
          window.dispatchEvent(
            new CustomEvent("monitorTunnelQualityEnabledChanged", {
              detail: {
                enabled: configs["monitor_tunnel_quality_enabled"] === "true",
                intervalSec: parseTunnelQualityIntervalSeconds(
                  configs[TUNNEL_QUALITY_INTERVAL_CONFIG_KEY],
                ),
              },
            }),
          );
        }
      } else {
        toast.error("保存配置失败: " + response.msg);
      }
    } catch {
      toast.error("保存配置出错，请重试");
    } finally {
      setSaving(false);
    }
  };

  // 检查配置项是否应该显示（依赖检查）
  const shouldShowItem = (item: ConfigItem): boolean => {
    if (!item.dependsOn || !item.dependsValue) {
      return true;
    }

    return configs[item.dependsOn] === item.dependsValue;
  };

  const getBrandInputRef = (key: BrandPreviewKey) => {
    return key === "app_logo" ? logoFileInputRef : faviconFileInputRef;
  };

  const triggerBrandFilePicker = (key: BrandPreviewKey) => {
    if (brandUploading[key]) {
      return;
    }

    getBrandInputRef(key).current?.click();
  };

  const clearBrandAsset = (key: BrandPreviewKey) => {
    handleConfigChange(key, "");
    setPreviewLoadFailed((prev) => ({ ...prev, [key]: false }));
  };

  const handleBrandFileChange = async (
    key: BrandPreviewKey,
    event: React.ChangeEvent<HTMLInputElement>,
  ) => {
    const file = event.target.files?.[0];

    if (!file) {
      return;
    }

    setBrandUploading((prev) => ({ ...prev, [key]: true }));

    try {
      const pngDataURL = await convertBrandAssetToPngDataURL(
        file,
        toBrandAssetKind(key),
      );

      handleConfigChange(key, pngDataURL);
      toast.success(
        key === "app_logo" ? "导航栏图标上传成功" : "浏览器标签图标上传成功",
      );
    } catch (error) {
      const message =
        error instanceof Error ? error.message : "图片处理失败，请重试";

      toast.error(message);
    } finally {
      setBrandUploading((prev) => ({ ...prev, [key]: false }));
      event.target.value = "";
    }
  };

  const handleBgImageUpload = async (
    e: React.ChangeEvent<HTMLInputElement>,
    key: BgImageKey,
  ) => {
    const file = e.target.files?.[0];

    if (!file) return;

    if (!file.type.startsWith("image/")) {
      toast.error("只能上传图片文件");

      return;
    }

    setBgImageUploading(key);
    try {
      const compressedImage = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();

        reader.onload = (event) => {
          const img = new Image();

          img.onload = () => {
            const canvas = document.createElement("canvas");
            let width = img.width;
            let height = img.height;
            const MAX_WIDTH = 1920;
            const MAX_HEIGHT = 1080;

            if (width > height) {
              if (width > MAX_WIDTH) {
                height = Math.round((height * MAX_WIDTH) / width);
                width = MAX_WIDTH;
              }
            } else {
              if (height > MAX_HEIGHT) {
                width = Math.round((width * MAX_HEIGHT) / height);
                height = MAX_HEIGHT;
              }
            }

            canvas.width = width;
            canvas.height = height;
            const ctx = canvas.getContext("2d");

            if (!ctx) {
              reject(new Error("Canvas context is null"));

              return;
            }
            ctx.drawImage(img, 0, 0, width, height);

            // Output as webp for better compression
            const dataUrl = canvas.toDataURL("image/webp", 0.8);

            resolve(dataUrl);
          };
          img.onerror = () => reject(new Error("图片加载失败"));
          img.src = event.target?.result as string;
        };
        reader.onerror = () => reject(new Error("文件读取失败"));
        reader.readAsDataURL(file);
      });

      handleConfigChange(key, compressedImage);
      toast.success("壁纸上传成功，保存配置后生效");
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "图片处理失败");
    } finally {
      setBgImageUploading(null);
      e.target.value = "";
    }
  };

  const renderBgImageUploader = (key: BgImageKey, label: string) => {
    const bgImage = configs[key] || "";
    const isDefault = key === "app_bg_image";
    const isImage =
      bgImage.startsWith("http") ||
      bgImage.startsWith("data:") ||
      bgImage.startsWith("/") ||
      bgImage.startsWith("blob:");
    const isTheme = bgImage === "theme";
    const isWallpaper = bgImage === "wallpaper";
    const isSolidColor = bgImage && !isImage && !isTheme && !isWallpaper;
    const isChanged = isEdited(key);

    return (
      <div
        className={`flex flex-col gap-2 rounded-lg border p-3 ${
          isChanged ? "border-warning-300" : "border-divider"
        }`}
      >
        <div className="flex items-baseline justify-between gap-2">
          <p className="text-sm font-medium">{label}</p>
          <p className="truncate text-xs text-default-500">
            {!isDefault && !bgImage
              ? "未单独设置，使用默认背景"
              : describeBackground(bgImage)}
          </p>
        </div>

        {bgImage && isImage && (
          <img
            alt={`${label}预览`}
            className="h-20 w-full rounded-md border border-divider object-cover"
            src={bgImage}
          />
        )}

        {bgImage && isSolidColor && (
          <div
            className="h-10 rounded-md border border-divider"
            style={{ backgroundColor: bgImage }}
          />
        )}

        <div className="flex flex-wrap items-center gap-2">
          <input
            ref={(node) => {
              if (node) bgImageFileInputRefs.current[key] = node;
            }}
            accept="image/*"
            className="hidden"
            type="file"
            onChange={(event) => void handleBgImageUpload(event, key)}
          />
          <Button
            isDisabled={bgImageUploading !== null && bgImageUploading !== key}
            isLoading={bgImageUploading === key}
            size="sm"
            variant="flat"
            onPress={() => bgImageFileInputRefs.current[key]?.click()}
          >
            上传图片
          </Button>
          {isDefault && (
            <Button
              isDisabled={bgImageUploading !== null || isWallpaper}
              size="sm"
              variant="flat"
              onPress={() => handleConfigChange(key, "wallpaper")}
            >
              内置壁纸
            </Button>
          )}
          {isDefault && (
            <Button
              isDisabled={bgImageUploading !== null || bgImage === "#ffffff"}
              size="sm"
              variant="flat"
              onPress={() => handleConfigChange(key, "#ffffff")}
            >
              白色纯色
            </Button>
          )}
          {bgImage && (
            <Button
              color="danger"
              isDisabled={bgImageUploading !== null}
              size="sm"
              variant="flat"
              onPress={() => handleConfigChange(key, "")}
            >
              {isDefault ? "恢复默认纯色" : "清除"}
            </Button>
          )}
        </div>
      </div>
    );
  };

  const renderBrandPreview = (key: BrandPreviewKey) => {
    const previewUrl = (configs[key] || "").trim();
    const appNamePreview = (configs.app_name || "").trim() || DEFAULT_APP_NAME;
    const failed = previewLoadFailed[key] === true;
    const showImage = previewUrl.length > 0 && !failed;

    return (
      <div className="flex min-w-0 flex-1 items-center rounded-md border border-divider bg-background px-2 py-1.5">
        {key === "app_logo" ? (
          <div className="flex min-w-0 items-center gap-2">
            {showImage ? (
              <img
                alt="导航栏图标预览"
                className="h-6 w-6 shrink-0 rounded-sm border border-divider object-cover"
                src={previewUrl}
                onError={() =>
                  setPreviewLoadFailed((prev) => ({ ...prev, [key]: true }))
                }
                onLoad={() =>
                  setPreviewLoadFailed((prev) => ({ ...prev, [key]: false }))
                }
              />
            ) : (
              <Logo className="shrink-0" size={24} />
            )}
            <span className="truncate text-sm font-semibold">
              {appNamePreview}
            </span>
          </div>
        ) : (
          <div className="flex min-w-0 items-center gap-2 rounded bg-default-100 px-2 py-0.5">
            {showImage ? (
              <img
                alt="浏览器标签图标预览"
                className="h-4 w-4 shrink-0 rounded-sm object-contain"
                src={previewUrl}
                onError={() =>
                  setPreviewLoadFailed((prev) => ({ ...prev, [key]: true }))
                }
                onLoad={() =>
                  setPreviewLoadFailed((prev) => ({ ...prev, [key]: false }))
                }
              />
            ) : (
              <img alt="" className="size-4 shrink-0" src={DEFAULT_FAVICON} />
            )}
            <span className="truncate text-xs text-default-600">
              {appNamePreview}
            </span>
          </div>
        )}
      </div>
    );
  };

  const renderBrandAssetUploader = (
    key: BrandPreviewKey,
    isChanged: boolean,
  ) => {
    const value = (configs[key] || "").trim();
    const uploading = brandUploading[key] === true;
    const failed = previewLoadFailed[key] === true;

    return (
      <div
        className={`space-y-1.5 rounded-lg border p-2 ${
          isChanged ? "border-warning-300" : "border-divider"
        }`}
      >
        <input
          ref={getBrandInputRef(key)}
          accept={BRAND_FILE_ACCEPT}
          className="hidden"
          disabled={uploading}
          type="file"
          onChange={(event) => {
            void handleBrandFileChange(key, event);
          }}
        />

        <div className="flex items-center gap-2">
          {renderBrandPreview(key)}
          <Button
            className="shrink-0"
            isLoading={uploading}
            size="sm"
            variant="flat"
            onPress={() => triggerBrandFilePicker(key)}
          >
            {value.length > 0 ? "替换" : "上传"}
          </Button>
          <Button
            className="shrink-0"
            color="danger"
            isDisabled={value.length === 0 || uploading}
            size="sm"
            variant="flat"
            onPress={() => clearBrandAsset(key)}
          >
            清除
          </Button>
        </div>

        {value.length > 0 && failed ? (
          <p className="text-xs text-danger">图片加载失败，请重新上传</p>
        ) : null}

        {value.length > 0 && !isPngDataURL(value) ? (
          <p className="text-xs text-warning-600 dark:text-warning-400">
            当前是旧版 URL 配置，建议重新上传图片以启用无闪烁加载
          </p>
        ) : null}
      </div>
    );
  };

  // 渲染不同类型的配置项
  const renderConfigItem = (item: ConfigItem) => {
    const isChanged = isEdited(item.key);

    switch (item.type) {
      case "bg_image":
        return (
          <div className="grid grid-cols-1 gap-2 lg:grid-cols-2">
            <div className="lg:col-span-2">
              {renderBgImageUploader("app_bg_image", "默认背景")}
            </div>
            {renderBgImageUploader("app_bg_image_light", "亮色模式壁纸")}
            {renderBgImageUploader("app_bg_image_dark", "暗色模式壁纸")}
          </div>
        );

      case "input": {
        if (isBrandPreviewKey(item.key)) {
          return renderBrandAssetUploader(item.key, isChanged);
        }

        const isTunnelQualityInterval =
          item.key === TUNNEL_QUALITY_INTERVAL_CONFIG_KEY;
        const intervalValue = isTunnelQualityInterval
          ? (configs[item.key] ?? String(DEFAULT_TUNNEL_QUALITY_INTERVAL_SEC))
          : (configs[item.key] ?? "");
        const intervalError =
          isTunnelQualityInterval && configs[item.key] !== undefined
            ? validateTunnelQualityInterval(intervalValue)
            : null;

        return (
          <Input
            aria-label={item.label}
            classNames={{
              input: "text-sm",
              inputWrapper: isChanged
                ? "border-warning-300 data-[hover=true]:border-warning-400"
                : "",
            }}
            endContent={isTunnelQualityInterval ? "秒" : undefined}
            errorMessage={intervalError || undefined}
            isInvalid={Boolean(intervalError)}
            max={
              isTunnelQualityInterval
                ? MAX_TUNNEL_QUALITY_INTERVAL_SEC
                : undefined
            }
            min={
              isTunnelQualityInterval
                ? MIN_TUNNEL_QUALITY_INTERVAL_SEC
                : undefined
            }
            placeholder={item.placeholder}
            size="sm"
            step={isTunnelQualityInterval ? 1 : undefined}
            type={isTunnelQualityInterval ? "number" : "text"}
            value={intervalValue}
            variant="bordered"
            onChange={(e) => handleConfigChange(item.key, e.target.value)}
          />
        );
      }

      case "switch":
        return (
          <Switch
            aria-label={item.label}
            className={isChanged ? "ring-2 ring-warning-300" : undefined}
            isSelected={configs[item.key] === "true"}
            size="sm"
            onValueChange={(checked) =>
              handleConfigChange(item.key, checked ? "true" : "false")
            }
          />
        );

      case "select":
        return (
          <Select
            aria-label={item.label}
            classNames={{
              trigger: isChanged
                ? "border-warning-300 data-[hover=true]:border-warning-400"
                : "",
            }}
            placeholder="请选择验证码类型"
            selectedKeys={configs[item.key] ? [configs[item.key]] : []}
            size="sm"
            variant="bordered"
            onSelectionChange={(keys) => {
              const selectedKey = Array.from(keys)[0] as string;

              if (selectedKey) {
                handleConfigChange(item.key, selectedKey);
              }
            }}
          >
            {item.options?.map((option) => (
              <SelectItem key={option.value} description={option.description}>
                {option.label}
              </SelectItem>
            )) || []}
          </Select>
        );

      default:
        return null;
    }
  };

  // 一个配置项：标题、控件、简短说明；开关放在右侧
  const renderItem = (key: string) => {
    const item = CONFIG_ITEMS.find((i) => i.key === key);

    if (!item || !shouldShowItem(item)) return null;

    return (
      <Field
        key={item.key}
        help={item.description}
        inline={item.type === "switch"}
        label={item.label}
      >
        {renderConfigItem(item)}
        {item.key === "github_proxy_url" && renderGithubProxyPresets()}
      </Field>
    );
  };

  // Quick picks for 加速地址: the panel's own mirror (built from 面板后端地址)
  // or the public proxy.
  const renderGithubProxyPresets = () => {
    const mirror = panelMirrorURL(configs.ip || "");
    const current = (configs.github_proxy_url || "").replace(/\/+$/, "");

    return (
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <Button
          color={current === mirror && mirror ? "primary" : "default"}
          size="sm"
          variant={current === mirror && mirror ? "solid" : "bordered"}
          onPress={() => {
            if (!mirror) {
              toast.error("请填写有效的面板后端地址");

              return;
            }
            handleConfigChange("github_proxy_url", mirror);
          }}
        >
          面板中转
        </Button>
        <Button
          size="sm"
          variant="bordered"
          onPress={() =>
            handleConfigChange("github_proxy_url", DEFAULT_GITHUB_PROXY)
          }
        >
          公共加速站
        </Button>
        {mirror && (
          <span className="break-all text-xs text-default-500">
            面板中转地址：{mirror}
          </span>
        )}
      </div>
    );
  };

  const handleExport = async () => {
    if (exportTypes.length === 0) {
      toast.error("请至少选择一种数据类型");

      return;
    }
    setExporting(true);
    try {
      await exportBackup(isAllTypesSelected(exportTypes) ? [] : exportTypes);
      toast.success("备份已生成");
      setExportSelectorOpen(false);
    } catch {
      toast.error("导出失败，请重试");
    } finally {
      setExporting(false);
    }
  };

  const triggerImportFilePicker = () => {
    if (importTypes.length === 0) {
      toast.error("请先选择要导入的数据类型");

      return;
    }

    setImportSelectorOpen(false);
    requestAnimationFrame(() => backupFileInputRef.current?.click());
  };

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];

    if (!file) return;

    if (importTypes.length === 0) {
      toast.error("请先选择要导入的数据类型");

      return;
    }

    setImportFileName(file.name);
    setImporting(true);

    try {
      const text = await file.text();
      const data: Record<string, unknown> = JSON.parse(text);

      const response = await importBackup({
        ...data,
        types: importTypes,
      });

      if (response.code !== 0) {
        toast.error(response.msg || "导入失败");

        return;
      }
      toast.success(<RestoreSummary result={response.data} />, {
        duration: 6000,
      });
      // Restored accounts end every session, this one too.
      if (response.data.usersImported > 0) logoutIn(3000);
      setImportTypes([]);
      setImportFileName("");
    } catch {
      toast.error("导入失败，请检查文件格式");
    } finally {
      setImporting(false);
      if (backupFileInputRef.current) {
        backupFileInputRef.current.value = "";
      }
    }
  };

  const toggleTypeSelection = (
    type: string,
    setTypes: React.Dispatch<React.SetStateAction<string[]>>,
  ) => {
    setTypes((prev) =>
      prev.includes(type)
        ? prev.filter((item) => item !== type)
        : [...prev, type],
    );
  };

  const isAllTypesSelected = (types: string[]) =>
    BACKUP_TYPE_VALUES.every((type) => types.includes(type));

  const renderTypeSelection = (
    label: string,
    selectedTypes: string[],
    setTypes: React.Dispatch<React.SetStateAction<string[]>>,
  ) => {
    const allSelected = isAllTypesSelected(selectedTypes);

    return (
      <div className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-sm font-medium text-default-700">{label}</span>
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant="flat"
              onPress={() =>
                setTypes(allSelected ? [] : [...BACKUP_TYPE_VALUES])
              }
            >
              {allSelected ? "取消全选" : "全选"}
            </Button>
            <Button size="sm" variant="light" onPress={() => setTypes([])}>
              清空
            </Button>
          </div>
        </div>

        <div className="grid grid-cols-2 gap-2">
          {BACKUP_TYPE_OPTIONS.map((option) => {
            const isSelected = selectedTypes.includes(option.value);

            return (
              <Checkbox
                key={option.value}
                className={`min-h-11 rounded-md border px-2 py-2 transition-colors ${
                  isSelected
                    ? "border-primary bg-primary/5"
                    : "border-divider hover:bg-default-50"
                }`}
                isSelected={isSelected}
                onValueChange={() =>
                  toggleTypeSelection(option.value, setTypes)
                }
              >
                {option.label}
              </Checkbox>
            );
          })}
        </div>
      </div>
    );
  };

  if (loading) {
    return (
      <div className="flex items-center justify-center min-h-[400px]">
        <Spinner label="加载配置中..." size="lg" />
      </div>
    );
  }
  if (loadError) {
    return (
      <EmptyHint
        action={{
          key: "reload",
          label: "重新加载",
          onPress: () => {
            setLoading(true);
            void loadConfigs();
          },
        }}
        text={loadError}
      />
    );
  }

  const sectionChanged = (key: SectionKey) =>
    (key === "network" && tokenTyped) ||
    (key === "backup" && gistEdited) ||
    (key === "notify" || key === "statuspage"
      ? Object.keys({ ...configs, ...originalConfigs }).filter((k) =>
          k.startsWith(key === "notify" ? "notify_" : "status_page_"),
        )
      : (SECTION_CONFIG_KEYS[key] ?? [])
    ).some(isEdited);

  const sectionProps = (key: SectionKey) => ({
    id: key,
    changed: sectionChanged(key),
  });

  const onOff = (key: string, on = "开", off = "关") =>
    configs[key] === "true" ? on : off;

  const tunnelQualitySummary =
    configs.monitor_tunnel_quality_enabled === "true"
      ? `隧道质量每 ${
          configs[TUNNEL_QUALITY_INTERVAL_CONFIG_KEY] ||
          DEFAULT_TUNNEL_QUALITY_INTERVAL_SEC
        } 秒检测`
      : "隧道质量检测关";

  const standalone = systemUpgradeInfo?.capability.standalone;
  const systemSummary = [
    systemUpgradeInfo?.currentVersion
      ? `当前 ${formatVersion(systemUpgradeInfo.currentVersion)}`
      : systemUpgradeLoading
        ? "加载版本中"
        : "未获取到版本",
    systemUpgradeInfo?.hasUpdate && systemUpgradeInfo.latestVersion
      ? `可升级到 ${systemUpgradeInfo.latestVersion}`
      : "",
    `数据库 ${storageSummary}`,
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <AnimatedPage className="max-w-4xl px-4 py-5 lg:px-7 lg:py-6">
      <PageHeader
        description="面板名称、登录安全、通知、备份与升级"
        title="系统设置"
      />

      <ConfigLayoutContext.Provider value={layout}>
        {!isH5 && (
          // Same tabs as the other pages; a dot marks unsaved edits.
          <PageTabs
            tabs={SECTIONS.map(([key, label]) => ({
              key,
              label,
              badge: sectionChanged(key) ? (
                <span
                  className="inline-block h-1.5 w-1.5 rounded-full bg-warning"
                  title="未保存"
                />
              ) : undefined,
            }))}
            value={shown ?? "basic"}
            onChange={selectSection}
          />
        )}
        <div
          className={isH5 && shown === null ? "border-t border-divider" : ""}
        >
          <ConfigSection
            {...sectionProps("basic")}
            summary={`${configs.app_name || "未设置名称"} · ${
              configs.ip || "未填后端地址"
            }`}
            title="基本"
          >
            {renderItem("app_name")}
            {renderItem("ip")}
            {renderItem("panel_domain")}
            {renderItem("app_logo")}
            {renderItem("app_favicon")}
            {renderItem("hide_footer_brand")}
          </ConfigSection>

          <ConfigSection
            {...sectionProps("appearance")}
            summary={`${describeBackground(configs.app_bg_image)} · 规则精简模式${onOff(
              "forward_compact_mode",
            )}`}
            title="外观"
          >
            {renderItem("app_bg_image")}
            {renderItem("forward_compact_mode")}
            <SubHeading>主题（点选即生效，不需要保存）</SubHeading>
            <div className="[&_[data-slot=card-content]]:p-0! [&_h2]:hidden [&>[data-slot=card]]:rounded-none! [&>[data-slot=card]]:border-0! [&>[data-slot=card]]:bg-none! [&>[data-slot=card]]:shadow-none! [&>[data-slot=card]]:backdrop-blur-none!">
              <ThemeSettings />
            </div>
          </ConfigSection>

          <ConfigSection
            {...sectionProps("security")}
            summary={`登录验证码${onOff("captcha_enabled")} · GitHub 登录${onOff(
              "github_login_enabled",
            )} · 拉取内网订阅${onOff("fetch_allow_local", "允许", "禁止")}`}
            title="安全与登录"
          >
            {renderItem("captcha_enabled")}
            {renderItem("cloudflare_site_key")}
            {renderItem("cloudflare_secret_key")}
            {renderItem("github_login_enabled")}
            {renderItem("github_oauth_client_id")}
            {renderItem("github_oauth_secret")}
            {renderItem("admin_password_login_disabled")}
            {renderItem("fetch_allow_local")}
          </ConfigSection>

          <ConfigSection
            {...sectionProps("network")}
            summary={`${tunnelQualitySummary} · 监控保留 ${
              configs.monitor_retention_days || 7
            } 天 · GitHub 加速${onOff("github_proxy_enabled")}`}
            title="服务器与监控"
          >
            {renderItem("monitor_tunnel_quality_enabled")}
            {renderItem(TUNNEL_QUALITY_INTERVAL_CONFIG_KEY)}
            {renderItem("monitor_retention_days")}
            {renderItem("github_proxy_enabled")}
            {renderItem("github_proxy_url")}
            <GithubToken token={githubToken} onChange={setGithubToken} />
          </ConfigSection>

          <ConfigSection
            {...sectionProps("latency")}
            summary={latencySummary(configs)}
            title="延迟测试点"
          >
            <LatencySettings configs={configs} onChange={handleConfigChange} />
          </ConfigSection>

          <ConfigSection
            {...sectionProps("notify")}
            summary={notifySummary(configs)}
            title="通知"
          >
            <NotifySettings
              configs={configs}
              originalConfigs={originalConfigs}
              onChange={handleConfigChange}
            />
          </ConfigSection>

          <ConfigSection
            {...sectionProps("statuspage")}
            summary={statusPageSummary(configs)}
            title="状态页"
          >
            <StatusPageSettings
              configs={configs}
              originalConfigs={originalConfigs}
              onChange={handleConfigChange}
            />
          </ConfigSection>

          <BackupSection
            backupFileInputRef={backupFileInputRef}
            exporting={exporting}
            gistDraft={gistDraft}
            handleFileChange={handleFileChange}
            importFileName={importFileName}
            importing={importing}
            sectionProps={sectionProps}
            setExportSelectorOpen={setExportSelectorOpen}
            setGistDraft={setGistDraft}
            setImportSelectorOpen={setImportSelectorOpen}
          />

          <SystemSection
            canTriggerSystemUpgrade={canTriggerSystemUpgrade}
            handleCheckSystemUpgrade={handleCheckSystemUpgrade}
            handleOpenSystemUpgradeModal={handleOpenSystemUpgradeModal}
            sectionProps={sectionProps}
            setSystemUpgradeSelectedVersion={setSystemUpgradeSelectedVersion}
            standalone={standalone}
            storageSummary={storageSummary}
            systemSummary={systemSummary}
            systemUpgradeChecking={systemUpgradeChecking}
            systemUpgradeExecuting={systemUpgradeExecuting}
            systemUpgradeInfo={systemUpgradeInfo}
            systemUpgradeLoading={systemUpgradeLoading}
            systemUpgradeReleases={systemUpgradeReleases}
            systemUpgradeReleasesMatchChannel={
              systemUpgradeReleasesMatchChannel
            }
            systemUpgradeSelectedVersion={systemUpgradeSelectedVersion}
          />
        </div>
      </ConfigLayoutContext.Provider>

      {/* 配置统一保存（公告除外），有修改时出现 */}
      {hasChanges && (
        <div
          className={`sticky z-20 mt-4 flex items-center gap-3 rounded-lg border border-divider bg-background px-3 py-2 shadow-sm ${
            isH5 ? "bottom-[calc(4.5rem+var(--safe-area-bottom))]" : "bottom-4"
          }`}
        >
          <span className="min-w-0 flex-1 truncate text-xs text-warning-700 dark:text-warning-300">
            有修改尚未保存
          </span>
          <Button
            className="shrink-0"
            color="primary"
            isLoading={saving}
            size="sm"
            onPress={handleSave}
          >
            {saving ? "保存中..." : "保存"}
          </Button>
        </div>
      )}

      <Modal
        classNames={{
          base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
        }}
        isOpen={exportSelectorOpen}
        scrollBehavior="inside"
        onOpenChange={setExportSelectorOpen}
      >
        <ModalContent>
          {(onClose) => (
            <>
              <ModalHeader>选择导出内容</ModalHeader>
              <ModalBody>
                {renderTypeSelection("导出内容", exportTypes, setExportTypes)}
                <p className="text-xs text-default-500">
                  备份含密钥和订阅链接，请妥善保管。
                </p>
              </ModalBody>
              <ModalFooter>
                <Button variant="light" onPress={onClose}>
                  取消
                </Button>
                <Button
                  color="primary"
                  isDisabled={exportTypes.length === 0}
                  isLoading={exporting}
                  onPress={handleExport}
                >
                  {isAllTypesSelected(exportTypes)
                    ? "导出完整备份"
                    : "导出所选内容"}
                </Button>
              </ModalFooter>
            </>
          )}
        </ModalContent>
      </Modal>

      <Modal
        classNames={{
          base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
        }}
        isOpen={importSelectorOpen}
        scrollBehavior="inside"
        onOpenChange={setImportSelectorOpen}
      >
        <ModalContent>
          {(onClose) => (
            <>
              <ModalHeader>选择导入内容</ModalHeader>
              <ModalBody>
                {renderTypeSelection("导入内容", importTypes, setImportTypes)}
                <BeforeRestore />
              </ModalBody>
              <ModalFooter>
                <Button variant="light" onPress={onClose}>
                  取消
                </Button>
                <Button
                  color="primary"
                  isDisabled={importTypes.length === 0}
                  onPress={triggerImportFilePicker}
                >
                  下一步选择文件
                </Button>
              </ModalFooter>
            </>
          )}
        </ModalContent>
      </Modal>

      <UpgradeModal
        handleConfirmSystemUpgrade={handleConfirmSystemUpgrade}
        setSystemUpgradeModalOpen={setSystemUpgradeModalOpen}
        systemUpgradeExecuting={systemUpgradeExecuting}
        systemUpgradeModalOpen={systemUpgradeModalOpen}
      />

      <Modal
        classNames={{
          base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
        }}
        isOpen={guard.asking}
        onOpenChange={(open) => !open && guard.stay()}
      >
        <ModalContent>
          <ModalHeader>有修改尚未保存</ModalHeader>
          <ModalBody>
            <p className="text-sm text-default-700">
              离开后，没有保存的修改会丢失。
            </p>
          </ModalBody>
          <ModalFooter>
            <Button variant="light" onPress={guard.stay}>
              继续编辑
            </Button>
            <Button
              color="danger"
              isDisabled={saving}
              variant="flat"
              onPress={discardEdits}
            >
              放弃修改
            </Button>
            {hasChanges && (
              <Button color="primary" isLoading={saving} onPress={handleSave}>
                {saving ? "保存中..." : "保存"}
              </Button>
            )}
          </ModalFooter>
        </ModalContent>
      </Modal>
    </AnimatedPage>
  );
}
