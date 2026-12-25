import type { Dispatch, SetStateAction } from "react";

import { useEffect, useState } from "react";

import { Button } from "@/shadcn-bridge/heroui/button";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
} from "@/shadcn-bridge/heroui/modal";
import { Node } from "@/pages/servers/types";

export interface RollbackNodeModalProps {
  confirmRollback: () => Promise<void>;
  nodeToRollback: Node | null;
  rollbackModalOpen: boolean;
  setRollbackModalOpen: Dispatch<SetStateAction<boolean>>;
}

/** Confirm rolling a node's agent back to the previous version. */
export function RollbackNodeModal({
  confirmRollback,
  nodeToRollback,
  rollbackModalOpen,
  setRollbackModalOpen,
}: RollbackNodeModalProps) {
  const running = nodeToRollback?.version?.split(" ")[0] ?? "";
  const previous = nodeToRollback?.previousVersion?.split(" ")[0] ?? "";
  const server = <strong>&quot;{nodeToRollback?.name}&quot;</strong>;
  const warning = !previous
    ? "面板没有这台服务器的升级记录，不知道会回到哪个版本。只有从面板升级 Agent 时才会留下旧程序；没有旧程序时会拒绝回退，运行不受影响。"
    : previous === running
      ? "已经回退过，或者上次升级没有成功时会这样。如果之后没有手动更换过程序，回退只会让 Agent 重启一次。"
      : "";

  return (
    <Modal
      classNames={{
        base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
      }}
      isOpen={rollbackModalOpen}
      placement="center"
      scrollBehavior="inside"
      size="2xl"
      onOpenChange={setRollbackModalOpen}
    >
      <ModalContent>
        {(onClose) => (
          <>
            <ModalHeader className="flex flex-col gap-1">
              <h2 className="text-xl font-bold">回退 Agent</h2>
            </ModalHeader>
            <ModalBody>
              {!previous ? (
                <p>确定要将服务器 {server} 上的 Agent 回退到上一个版本吗？</p>
              ) : previous === running ? (
                <p>
                  服务器 {server} 上的 Agent 已经是上一个版本{" "}
                  <strong>{previous}</strong>，仍要回退吗？
                </p>
              ) : (
                <p>
                  确定要将服务器 {server} 上的 Agent 从 {running} 回退到{" "}
                  <strong>{previous}</strong> 吗？
                </p>
              )}
              {warning && (
                <p className="rounded-lg bg-warning-50 p-3 text-sm text-warning-700 dark:bg-warning-500/10 dark:text-warning-400">
                  {warning}
                </p>
              )}
              <p className="text-small text-default-500">
                Agent 会自动重启，期间面板将短暂显示服务器离线。
              </p>
            </ModalBody>
            <ModalFooter>
              <Button variant="light" onPress={onClose}>
                取消
              </Button>
              <Button color="secondary" onPress={confirmRollback}>
                回退
              </Button>
            </ModalFooter>
          </>
        )}
      </ModalContent>
    </Modal>
  );
}

/** Ticked whenever a delete dialog opens: deleting usually means retiring the server. */
function useUninstallChoice(open: boolean) {
  const [uninstall, setUninstall] = useState(true);

  useEffect(() => {
    if (open) setUninstall(true);
  }, [open]);

  return [uninstall, setUninstall] as const;
}

function UninstallAgentOption({
  isSelected,
  onValueChange,
}: {
  isSelected: boolean;
  onValueChange: (value: boolean) => void;
}) {
  return (
    <div className="space-y-1 border-y border-divider py-2.5">
      <Checkbox isSelected={isSelected} size="sm" onValueChange={onValueChange}>
        同时卸载服务器上的 Agent
      </Checkbox>
      <p className="pl-6 text-xs text-default-500">
        停止并删除 Agent、内核和 nftables
        规则，恢复调优前的系统参数。服务器离线时，会在它下次连接面板时卸载。只想把服务器移到另一个面板时请取消勾选。
      </p>
    </div>
  );
}

export interface DeleteNodeModalProps {
  confirmDelete: (uninstall: boolean) => Promise<void>;
  deleteLoading: boolean;
  deleteModalOpen: boolean;
  nodeToDelete: Node | null;
  setDeleteModalOpen: Dispatch<SetStateAction<boolean>>;
}

/** Confirm deleting one node. */
export function DeleteNodeModal({
  confirmDelete,
  deleteLoading,
  deleteModalOpen,
  nodeToDelete,
  setDeleteModalOpen,
}: DeleteNodeModalProps) {
  const [uninstall, setUninstall] = useUninstallChoice(deleteModalOpen);

  return (
    <Modal
      classNames={{
        base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
      }}
      isOpen={deleteModalOpen}
      placement="center"
      scrollBehavior="inside"
      size="2xl"
      onOpenChange={setDeleteModalOpen}
    >
      <ModalContent>
        {(onClose) => (
          <>
            <ModalHeader className="flex flex-col gap-1">
              <h2 className="text-xl font-bold">确认删除</h2>
            </ModalHeader>
            <ModalBody>
              <p>
                确定要删除服务器{" "}
                <strong>&quot;{nodeToDelete?.name}&quot;</strong> 吗？
              </p>
              <p className="text-small text-default-500">
                此操作不可恢复，请谨慎操作。
              </p>
              <UninstallAgentOption
                isSelected={uninstall}
                onValueChange={setUninstall}
              />
            </ModalBody>
            <ModalFooter>
              <Button variant="light" onPress={onClose}>
                取消
              </Button>
              <Button
                color="danger"
                isLoading={deleteLoading}
                onPress={() => void confirmDelete(uninstall)}
              >
                {deleteLoading ? "删除中..." : "删除"}
              </Button>
            </ModalFooter>
          </>
        )}
      </ModalContent>
    </Modal>
  );
}

export interface BatchDeleteNodesModalProps {
  batchDeleteModalOpen: boolean;
  batchLoading: boolean;
  handleBatchDelete: (uninstall: boolean) => Promise<void>;
  selectedIds: Set<number>;
  setBatchDeleteModalOpen: Dispatch<SetStateAction<boolean>>;
}

/** Confirm deleting the selected nodes. */
export function BatchDeleteNodesModal({
  batchDeleteModalOpen,
  batchLoading,
  handleBatchDelete,
  selectedIds,
  setBatchDeleteModalOpen,
}: BatchDeleteNodesModalProps) {
  const [uninstall, setUninstall] = useUninstallChoice(batchDeleteModalOpen);

  return (
    <Modal
      classNames={{
        base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
      }}
      isOpen={batchDeleteModalOpen}
      placement="center"
      scrollBehavior="inside"
      size="md"
      onOpenChange={setBatchDeleteModalOpen}
    >
      <ModalContent>
        {(onClose) => (
          <>
            <ModalHeader className="flex flex-col gap-1">
              <h2 className="text-xl font-bold">确认删除</h2>
            </ModalHeader>
            <ModalBody>
              <p>
                确定要删除选中的 <strong>{selectedIds.size}</strong>{" "}
                个服务器吗？
              </p>
              <p className="text-small text-default-500">
                此操作不可恢复，请谨慎操作。
              </p>
              <UninstallAgentOption
                isSelected={uninstall}
                onValueChange={setUninstall}
              />
            </ModalBody>
            <ModalFooter>
              <Button variant="light" onPress={onClose}>
                取消
              </Button>
              <Button
                color="danger"
                isLoading={batchLoading}
                onPress={() => void handleBatchDelete(uninstall)}
              >
                {batchLoading ? "删除中..." : "删除"}
              </Button>
            </ModalFooter>
          </>
        )}
      </ModalContent>
    </Modal>
  );
}
