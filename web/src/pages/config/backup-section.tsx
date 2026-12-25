import type { ChangeEvent, Dispatch, RefObject, SetStateAction } from "react";

import { GistBackup, type GistDraft } from "@/pages/config/gist-backup";
import { SectionKey } from "@/pages/config/items";
import { ConfigSection, Field } from "@/pages/config/section";
import { Button } from "@/shadcn-bridge/heroui/button";

export function BackupSection({
  sectionProps,
  importing,
  exporting,
  setExportSelectorOpen,
  backupFileInputRef,
  handleFileChange,
  importFileName,
  setImportSelectorOpen,
  gistDraft,
  setGistDraft,
}: {
  sectionProps: (key: SectionKey) => { id: SectionKey; changed: boolean };
  importing: boolean;
  exporting: boolean;
  setExportSelectorOpen: Dispatch<SetStateAction<boolean>>;
  backupFileInputRef: RefObject<HTMLInputElement>;
  handleFileChange: (e: ChangeEvent<HTMLInputElement>) => Promise<void>;
  importFileName: string;
  setImportSelectorOpen: Dispatch<SetStateAction<boolean>>;
  gistDraft: GistDraft;
  setGistDraft: Dispatch<SetStateAction<GistDraft>>;
}) {
  return (
    <ConfigSection
      {...sectionProps("backup")}
      summary={
        importing
          ? "正在导入..."
          : exporting
            ? "正在导出..."
            : "导出或导入 JSON 备份"
      }
      title="备份与恢复"
    >
      <Field
        inline
        help="全选可导出完整配置，包括订阅用量和转发计量记录。"
        label="导出数据"
      >
        <Button
          isLoading={exporting}
          size="sm"
          variant="flat"
          onPress={() => setExportSelectorOpen(true)}
        >
          {exporting ? "导出中..." : "选择并导出"}
        </Button>
      </Field>

      <input
        ref={backupFileInputRef}
        accept=".json"
        className="hidden"
        type="file"
        onChange={handleFileChange}
      />
      <Field
        inline
        help={
          importFileName
            ? `已选择：${importFileName}`
            : "将文件中选定的数据合并到当前面板。"
        }
        label="导入数据"
      >
        <Button
          isLoading={importing}
          size="sm"
          variant="flat"
          onPress={() => setImportSelectorOpen(true)}
        >
          {importing ? "导入中..." : "选择并导入"}
        </Button>
      </Field>

      <GistBackup draft={gistDraft} onChange={setGistDraft} />
    </ConfigSection>
  );
}
