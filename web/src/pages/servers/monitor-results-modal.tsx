import type {
  ServiceMonitorApiItem,
  ServiceMonitorResultApiItem,
} from "@/api/types";
import type { Dispatch, SetStateAction } from "react";

import { Play, RefreshCw } from "lucide-react";

import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";

const formatDateTime = (ts: number): string => {
  return new Date(ts).toLocaleString("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
};

export function MonitorResultsModal({
  resultsModalOpen,
  setResultsModalOpen,
  setResultsMonitorId,
  resultsMonitor,
  nodeMap,
  modalResults,
  resultsMonitorId,
  resultsLimit,
  setResultsLimit,
  handleRunMonitor,
  resultsLoading,
  loadResultsForModal,
}: {
  resultsModalOpen: boolean;
  setResultsModalOpen: Dispatch<SetStateAction<boolean>>;
  setResultsMonitorId: Dispatch<SetStateAction<number | null>>;
  resultsMonitor: ServiceMonitorApiItem | null;
  nodeMap: Map<
    number,
    { id: number; name: string; connectionStatus: string; version?: string }
  >;
  modalResults: ServiceMonitorResultApiItem[];
  resultsMonitorId: number | null;
  resultsLimit: number;
  setResultsLimit: Dispatch<SetStateAction<number>>;
  handleRunMonitor: (id: number) => Promise<void>;
  resultsLoading: boolean;
  loadResultsForModal: () => Promise<void>;
}) {
  return (
    <Modal
      isOpen={resultsModalOpen}
      scrollBehavior="inside"
      size="xl"
      onClose={() => {
        setResultsModalOpen(false);
        setResultsMonitorId(null);
      }}
    >
      <ModalContent>
        <ModalHeader
          closable
          className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between"
        >
          <div className="min-w-0">
            <div className="text-base font-semibold truncate">
              监控记录
              {resultsMonitor?.name ? ` - ${resultsMonitor.name}` : ""}
            </div>
            {resultsMonitor?.nodeId && resultsMonitor.nodeId > 0 ? (
              <div className="text-xs text-default-500 truncate">
                服务器:{" "}
                {nodeMap.get(resultsMonitor.nodeId)?.name ||
                  resultsMonitor.nodeId}
              </div>
            ) : (
              <div className="text-xs text-default-500 truncate">面板执行</div>
            )}

            {modalResults.length > 0 ? (
              <div className="text-xs text-default-500 truncate">
                最新检查:{" "}
                <span className="font-mono">
                  {formatDateTime(modalResults[0].timestamp)}
                </span>
              </div>
            ) : null}
          </div>
          {resultsMonitorId != null ? (
            <div className="flex shrink-0 items-center gap-2">
              <Select
                className="w-28"
                selectedKeys={[String(resultsLimit)]}
                onSelectionChange={(keys) => {
                  const v = Number(Array.from(keys)[0]);

                  if (v > 0) setResultsLimit(v);
                }}
              >
                <SelectItem key="20">20条</SelectItem>
                <SelectItem key="50">50条</SelectItem>
                <SelectItem key="100">100条</SelectItem>
                <SelectItem key="200">200条</SelectItem>
              </Select>
              <Button
                size="sm"
                variant="flat"
                onPress={() =>
                  resultsMonitorId != null && handleRunMonitor(resultsMonitorId)
                }
              >
                <Play className="w-4 h-4" />
                检查
              </Button>
              <Button
                isLoading={resultsLoading}
                size="sm"
                variant="flat"
                onPress={() => void loadResultsForModal()}
              >
                <RefreshCw className="w-4 h-4" />
                刷新
              </Button>
            </div>
          ) : null}
        </ModalHeader>
        <ModalBody>
          {resultsLoading ? (
            <div className="flex justify-center py-10">
              <RefreshCw className="w-6 h-6 animate-spin" />
            </div>
          ) : modalResults.length > 0 ? (
            <div className="divide-y divide-divider">
              {modalResults.map((r) => (
                <div key={r.id} className="py-2">
                  <div className="flex items-center gap-2 text-sm">
                    <span
                      className={`h-2 w-2 shrink-0 rounded-full ${r.success === 1 ? "bg-success" : "bg-danger"}`}
                      title={r.success === 1 ? "成功" : "失败"}
                    />
                    <span className="font-mono text-xs text-default-600">
                      {formatDateTime(r.timestamp)}
                    </span>
                    <span className="ml-auto font-mono text-xs">
                      {r.success === 1 ? `${r.latencyMs.toFixed(0)}ms` : "-"}
                    </span>
                    <span
                      className={`w-8 text-right text-xs ${r.success === 1 ? "text-default-500" : "text-danger"}`}
                    >
                      {r.success === 1 ? "成功" : "失败"}
                    </span>
                  </div>
                  {r.errorMessage && (
                    <div className="mt-0.5 break-all pl-4 text-xs text-danger">
                      {r.errorMessage}
                    </div>
                  )}
                </div>
              ))}
            </div>
          ) : (
            <div className="text-center py-10 text-default-500">
              暂无监控记录
            </div>
          )}
        </ModalBody>
      </ModalContent>
    </Modal>
  );
}
