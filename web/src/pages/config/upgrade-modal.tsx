import type { Dispatch, SetStateAction } from "react";

import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";

export function UpgradeModal({
  systemUpgradeModalOpen,
  systemUpgradeExecuting,
  setSystemUpgradeModalOpen,
  handleConfirmSystemUpgrade,
}: {
  systemUpgradeModalOpen: boolean;
  systemUpgradeExecuting: boolean;
  setSystemUpgradeModalOpen: Dispatch<SetStateAction<boolean>>;
  handleConfirmSystemUpgrade: () => Promise<void>;
}) {
  return (
    <Modal
      classNames={{
        base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
      }}
      isOpen={systemUpgradeModalOpen}
      onOpenChange={(open) => {
        if (!systemUpgradeExecuting) {
          setSystemUpgradeModalOpen(open);
        }
      }}
    >
      <ModalContent>
        {(onClose) => (
          <>
            <ModalHeader>确认面板升级</ModalHeader>
            <ModalBody>
              <div className="space-y-3 text-sm text-default-700">
                <p>
                  升级过程需要访问 Docker
                  Socket，并会在短时间内中断当前面板服务。
                </p>
                <p>
                  请确认已经允许面板管理容器与宿主机 Docker
                  交互，并且可以接受升级期间的临时不可用。
                </p>
                <div className="space-y-2 rounded-lg border border-warning-200 bg-warning-50 px-4 py-3 text-warning-800 dark:border-warning-900/40 dark:bg-warning-950/30 dark:text-warning-300">
                  <p className="text-xs font-medium">升级前请确认</p>
                  <ul className="list-disc space-y-1 pl-4 text-xs">
                    <li>Docker Socket 可用且挂载权限正常。</li>
                    <li>当前面板允许短暂停止和重启。</li>
                    <li>已选择正确的更新通道与目标版本。</li>
                  </ul>
                </div>
              </div>
            </ModalBody>
            <ModalFooter>
              <Button
                isDisabled={systemUpgradeExecuting}
                variant="light"
                onPress={onClose}
              >
                取消
              </Button>
              <Button
                color="primary"
                isDisabled={systemUpgradeExecuting}
                isLoading={systemUpgradeExecuting}
                onPress={handleConfirmSystemUpgrade}
              >
                升级
              </Button>
            </ModalFooter>
          </>
        )}
      </ModalContent>
    </Modal>
  );
}
