import type { Forward } from "@/pages/nodes/forward/types";

import { useState } from "react";
import toast from "react-hot-toast";

import { createForward } from "@/api";
import {
  convertNyItemToForwardInput,
  formatRuleLine,
  parseNyFormatData,
  parseRuleLine,
  type ImportLine,
} from "@/pages/nodes/forward/import-format";
import { ImportFormat, ImportResult } from "@/pages/nodes/forward/types";
import { copyWithToast } from "@/utils/clipboard";
import { savedWarnings } from "@/utils/warnings";

/** The rules of a tunnel as text, and the dialog that shows it. */
export function useExport(forwards: Forward[]) {
  const [exportModalOpen, setExportModalOpen] = useState(false);
  const [exportData, setExportData] = useState("");
  const [exportLoading, setExportLoading] = useState(false);
  const [selectedTunnelForExport, setSelectedTunnelForExport] = useState<
    number | null
  >(null);

  const start = () => {
    setSelectedTunnelForExport(null);
    setExportData("");
    setExportModalOpen(true);
  };

  const executeExport = () => {
    if (!selectedTunnelForExport) {
      toast.error("请选择要导出的隧道");

      return;
    }

    setExportLoading(true);

    try {
      // 整条隧道的规则，不受列表筛选影响
      const forwardsToExport = forwards.filter(
        (forward) => forward.tunnelId === selectedTunnelForExport,
      );

      if (forwardsToExport.length === 0) {
        toast.error("所选隧道没有规则数据");
        setExportLoading(false);

        return;
      }

      setExportData(forwardsToExport.map(formatRuleLine).join("\n"));
    } catch {
      toast.error("导出失败");
    } finally {
      setExportLoading(false);
    }
  };

  const copyExportData = async () => {
    await copyWithToast(exportData, "已复制规则数据");
  };

  return {
    start,
    loading: exportLoading,
    modal: {
      copyExportData,
      executeExport,
      exportData,
      exportLoading,
      exportModalOpen,
      selectedTunnelForExport,
      setExportData,
      setExportModalOpen,
      setSelectedTunnelForExport,
    },
  };
}

/** Rules from text, and the dialog that takes it. */
export function useImport(refresh: () => Promise<unknown>) {
  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importData, setImportData] = useState("");
  const [importLoading, setImportLoading] = useState(false);
  const [importFormat, setImportFormat] = useState<ImportFormat>("qingzhou");
  const [selectedTunnelForImport, setSelectedTunnelForImport] = useState<
    number | null
  >(null);
  const [importResults, setImportResults] = useState<ImportResult[]>([]);

  const start = () => {
    setImportData("");
    setImportResults([]);
    setSelectedTunnelForImport(null);
    setImportModalOpen(true);
  };

  const executeImport = async () => {
    if (!importData.trim()) {
      toast.error("请输入要导入的数据");

      return;
    }

    if (!selectedTunnelForImport) {
      toast.error("请选择要导入的隧道");

      return;
    }

    setImportLoading(true);
    setImportResults([]);

    try {
      const items: ImportLine[] =
        importFormat === "ny"
          ? parseNyFormatData(importData).map(({ line, parsed, error }) => ({
              line,
              error,
              rule: parsed && convertNyItemToForwardInput(parsed),
            }))
          : importData
              .split("\n")
              .filter((line) => line.trim())
              .map((line) => parseRuleLine(line.trim()));

      if (items.length === 0) {
        toast.error("未解析到有效的ny格式数据");

        return;
      }

      // A new rule goes to the top of the list: begun with the last line, they
      // end up in the order of the text.
      for (const { line, rule, error = "" } of items.reverse()) {
        const result = { line, success: false, message: error };

        if (rule) {
          try {
            const response = await createForward({
              ...rule,
              tunnelId: selectedTunnelForImport,
            });

            result.success = response.code === 0;
            result.message = result.success
              ? ["创建成功", ...savedWarnings(response.data)].join("；")
              : response.msg || "创建失败";
          } catch {
            result.message = "网络错误，创建失败";
          }
        }
        setImportResults((prev) => [result, ...prev]);
      }

      toast.success("导入执行完成");

      await refresh();
    } catch {
      toast.error("导入过程中发生错误");
    } finally {
      setImportLoading(false);
    }
  };

  return {
    start,
    modal: {
      executeImport,
      importData,
      importFormat,
      importLoading,
      importModalOpen,
      importResults,
      selectedTunnelForImport,
      setImportData,
      setImportFormat,
      setImportModalOpen,
      setImportResults,
      setSelectedTunnelForImport,
    },
  };
}
