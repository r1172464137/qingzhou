import type { InboundApiItem, SplitCategory, SplitRule } from "@/api/types";

import { useState } from "react";
import toast from "react-hot-toast";

import { DROP_NOTICE, savedDespiteDrop } from "./save-recovery";
import { SplitRulesEditor } from "./split-rules";
import { TargetButton, TargetPicker } from "./target-picker";
import { OutboundIPSelect } from "./outbound-ip-select";

import { updateInboundSplit } from "@/api";
import { Button } from "@/shadcn-bridge/heroui/button";
import {
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@/shadcn-bridge/heroui/modal";

/** 出站: where an inbound's traffic leaves — IP version, default exit and 分流 rules. */
export function SplitModal({
  item,
  kernelVersion,
  inbounds,
  categories,
  onClose,
  onSaved,
}: {
  item: InboundApiItem | null;
  kernelVersion?: string;
  inbounds: InboundApiItem[];
  categories: SplitCategory[];
  onClose: () => void;
  onSaved: () => void;
}) {
  return (
    <Modal
      classNames={{
        base: "!w-[calc(100%-32px)] !mx-auto sm:!w-full overflow-hidden",
      }}
      isDismissable={false}
      isOpen={Boolean(item)}
      placement="center"
      scrollBehavior="inside"
      size="2xl"
      onOpenChange={(open) => !open && onClose()}
    >
      <ModalContent>
        {item && (
          <SplitForm
            key={item.id}
            categories={categories}
            inbounds={inbounds}
            item={item}
            kernelVersion={kernelVersion}
            onClose={onClose}
            onSaved={onSaved}
          />
        )}
      </ModalContent>
    </Modal>
  );
}

function SplitForm({
  item,
  kernelVersion,
  inbounds,
  categories,
  onClose,
  onSaved,
}: {
  item: InboundApiItem;
  kernelVersion?: string;
  inbounds: InboundApiItem[];
  categories: SplitCategory[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [outboundId, setOutboundId] = useState(
    item.outboundId ? String(item.outboundId) : "",
  );
  const [rules, setRules] = useState<SplitRule[]>(item.splitRules ?? []);
  const [sorting, setSorting] = useState(false);
  const [saving, setSaving] = useState(false);
  /** Why the panel or the server did not take the last save. */
  const [refused, setRefused] = useState("");
  const [outboundIpStrategy, setOutboundIpStrategy] = useState(
    item.outboundIpStrategy || "auto",
  );
  const [picking, setPicking] = useState(false);

  const targets = inbounds.filter((i) => i.id !== item.id && i.enabled);
  const outboundMissing =
    outboundId !== "" && !targets.some((i) => String(i.id) === outboundId);

  const submit = async () => {
    if (rules.some((r) => r.action === "proxy" && !r.outboundId)) {
      toast.error("请为每条分流规则选择去向");

      return;
    }
    setSaving(true);
    setRefused("");
    try {
      const res = await updateInboundSplit({
        id: item.id,
        outboundId: Number(outboundId) || 0,
        expectedTime: item.updatedTime,
        splitRules: rules,
        outboundIpStrategy,
      });

      if (res.code !== 0) {
        if (await savedDespiteDrop(res, item.id, item.updatedTime)) {
          toast.success(DROP_NOTICE, { duration: 6000 });
          onClose();
          onSaved();

          return;
        }
        setRefused(res.msg || "保存失败");

        return;
      }
      if (res.msg && res.msg !== "操作成功") {
        toast(res.msg, { icon: "⚠️", duration: 6000 });
      } else {
        toast.success("已保存并下发");
      }
      onClose();
      onSaved();
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <ModalHeader className="flex flex-col gap-1">
        <h2 className="text-lg font-bold">出站</h2>
        <p className="truncate text-small font-normal text-default-500">
          {item.name}
        </p>
      </ModalHeader>
      <ModalBody className="space-y-5">
        <fieldset className="space-y-4" disabled={sorting || saving}>
          <OutboundIPSelect
            kernelType={item.kernelType}
            kernelVersion={kernelVersion}
            value={outboundIpStrategy}
            onChange={setOutboundIpStrategy}
          />
          <section className="space-y-2">
            <p className="text-sm font-medium">默认去向</p>
            <TargetButton
              missing={outboundMissing}
              targets={targets}
              value={outboundId || "direct"}
              onPress={() => setPicking(true)}
            />
            <p
              className={`text-xs ${outboundMissing ? "text-danger" : "text-default-400"}`}
            >
              {outboundMissing
                ? "原出站节点已停用或删除，请重新选择出口"
                : "原始凭据与未分配策略的成员使用节点规则。"}
            </p>
          </section>
        </fieldset>
        <SplitRulesEditor
          busy={saving}
          categories={categories}
          inboundId={item.id}
          rules={rules}
          targets={targets}
          onChange={async (next) => {
            setRules(next);
          }}
          onSorting={setSorting}
        />
        <TargetPicker
          isOpen={picking}
          targets={targets}
          title="默认去向"
          value={outboundId || "direct"}
          onClose={() => setPicking(false)}
          onPick={(key) => setOutboundId(key === "direct" ? "" : key)}
        />
      </ModalBody>
      <ModalFooter error={refused}>
        <Button variant="light" onPress={onClose}>
          取消
        </Button>
        <Button
          color="primary"
          isDisabled={sorting}
          isLoading={saving}
          onPress={submit}
        >
          保存并下发
        </Button>
      </ModalFooter>
    </>
  );
}
