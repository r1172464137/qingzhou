import type {
  ServiceMonitorApiItem,
  ServiceMonitorLimitsApiData,
} from "@/api/types";
import type { Dispatch, SetStateAction } from "react";

import { Button } from "@/shadcn-bridge/heroui/button";
import { Input } from "@/shadcn-bridge/heroui/input";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";
import { Select, SelectItem } from "@/shadcn-bridge/heroui/select";
import { Switch } from "@/shadcn-bridge/heroui/switch";

export function MonitorFormModal({
  editModalOpen,
  setEditModalOpen,
  editingMonitor,
  monitorForm,
  setMonitorForm,
  onlineNodes,
  resolvedServiceMonitorLimits,
  submitLoading,
  handleSubmitMonitor,
}: {
  editModalOpen: boolean;
  setEditModalOpen: Dispatch<SetStateAction<boolean>>;
  editingMonitor: ServiceMonitorApiItem | null;
  monitorForm: {
    name: string;
    type: "tcp" | "icmp";
    target: string;
    intervalSec: number;
    timeoutSec: number;
    nodeId: number;
    enabled: boolean;
  };
  setMonitorForm: Dispatch<
    SetStateAction<{
      name: string;
      type: "tcp" | "icmp";
      target: string;
      intervalSec: number;
      timeoutSec: number;
      nodeId: number;
      enabled: boolean;
    }>
  >;
  onlineNodes: {
    id: number;
    name: string;
    connectionStatus: string;
    version?: string;
  }[];
  resolvedServiceMonitorLimits: ServiceMonitorLimitsApiData;
  submitLoading: boolean;
  handleSubmitMonitor: () => Promise<void>;
}) {
  return (
    <Modal
      isDismissable={false}
      isOpen={editModalOpen}
      onClose={() => setEditModalOpen(false)}
    >
      <ModalContent>
        <ModalHeader>{editingMonitor ? "编辑监控" : "添加监控"}</ModalHeader>
        <ModalBody className="space-y-4">
          <Input
            label="名称"
            placeholder="例如: Google DNS"
            value={monitorForm.name}
            onChange={(e) =>
              setMonitorForm((f) => ({ ...f, name: e.target.value }))
            }
          />
          <Select
            label="类型"
            selectedKeys={[monitorForm.type]}
            onSelectionChange={(keys) => {
              const nextType = Array.from(keys)[0] as "tcp" | "icmp";

              setMonitorForm((f) => {
                let nextNodeId = f.nodeId;

                if (nextType === "icmp" && (!nextNodeId || nextNodeId <= 0)) {
                  nextNodeId = onlineNodes.length > 0 ? onlineNodes[0].id : 0;
                }

                return {
                  ...f,
                  type: nextType,
                  nodeId: nextNodeId,
                };
              });
            }}
          >
            <SelectItem key="tcp">TCP</SelectItem>
            <SelectItem key="icmp">ICMP Ping</SelectItem>
          </Select>
          <Input
            label="目标"
            placeholder={
              monitorForm.type === "icmp"
                ? "例如: 8.8.8.8 或 1.1.1.1"
                : "例如: 8.8.8.8:53"
            }
            value={monitorForm.target}
            onChange={(e) =>
              setMonitorForm((f) => ({ ...f, target: e.target.value }))
            }
          />
          <div className="grid grid-cols-2 gap-4">
            <Input
              description={`最小 ${resolvedServiceMonitorLimits.minIntervalSec}s（扫描周期 ${resolvedServiceMonitorLimits.checkerScanIntervalSec}s）`}
              errorMessage={
                monitorForm.intervalSec <
                resolvedServiceMonitorLimits.minIntervalSec
                  ? `不能小于 ${resolvedServiceMonitorLimits.minIntervalSec}s`
                  : undefined
              }
              isInvalid={
                monitorForm.intervalSec <
                resolvedServiceMonitorLimits.minIntervalSec
              }
              label="检查间隔(秒)"
              type="number"
              value={String(monitorForm.intervalSec)}
              onChange={(e) =>
                setMonitorForm((f) => ({
                  ...f,
                  intervalSec:
                    Number(e.target.value) ||
                    resolvedServiceMonitorLimits.defaultIntervalSec,
                }))
              }
            />
            <Input
              description={`范围 ${resolvedServiceMonitorLimits.minTimeoutSec}-${resolvedServiceMonitorLimits.maxTimeoutSec}s`}
              errorMessage={
                monitorForm.timeoutSec <
                  resolvedServiceMonitorLimits.minTimeoutSec ||
                monitorForm.timeoutSec >
                  resolvedServiceMonitorLimits.maxTimeoutSec
                  ? `需在 ${resolvedServiceMonitorLimits.minTimeoutSec}-${resolvedServiceMonitorLimits.maxTimeoutSec}s 范围内`
                  : undefined
              }
              isInvalid={
                monitorForm.timeoutSec <
                  resolvedServiceMonitorLimits.minTimeoutSec ||
                monitorForm.timeoutSec >
                  resolvedServiceMonitorLimits.maxTimeoutSec
              }
              label="超时时间(秒)"
              type="number"
              value={String(monitorForm.timeoutSec)}
              onChange={(e) =>
                setMonitorForm((f) => ({
                  ...f,
                  timeoutSec:
                    Number(e.target.value) ||
                    resolvedServiceMonitorLimits.defaultTimeoutSec,
                }))
              }
            />
          </div>
          <Select
            label="执行服务器"
            selectedKeys={
              monitorForm.type === "icmp"
                ? monitorForm.nodeId
                  ? [String(monitorForm.nodeId)]
                  : []
                : monitorForm.nodeId
                  ? [String(monitorForm.nodeId)]
                  : ["0"]
            }
            onSelectionChange={(keys) =>
              setMonitorForm((f) => ({
                ...f,
                nodeId: Number(Array.from(keys)[0]),
              }))
            }
          >
            {monitorForm.type !== "icmp" && (
              <SelectItem key="0">面板执行</SelectItem>
            )}
            {onlineNodes.map((node) => (
              <SelectItem key={String(node.id)}>{node.name}</SelectItem>
            ))}
          </Select>
          <div className="flex items-center gap-2">
            <Switch
              isSelected={monitorForm.enabled}
              onValueChange={(v) =>
                setMonitorForm((f) => ({ ...f, enabled: v }))
              }
            />
            <span className="text-sm">启用</span>
          </div>
        </ModalBody>
        <ModalFooter>
          <Button variant="light" onPress={() => setEditModalOpen(false)}>
            取消
          </Button>
          <Button
            color="primary"
            isLoading={submitLoading}
            onPress={handleSubmitMonitor}
          >
            {editingMonitor ? "更新" : "创建"}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}
