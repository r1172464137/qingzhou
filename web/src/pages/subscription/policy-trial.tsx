import type { Member } from "@/api/members";
import type {
  PolicyEntry,
  RoutePolicy,
  SplitTrial,
  SplitHit,
} from "@/api/routing-policies";
import type { InboundApiItem } from "@/api/types";

import { useRef, useState } from "react";
import { ChevronDown, Route } from "lucide-react";

import { inspectRules } from "@/api/routing-policies";
import { exitName } from "@/pages/inbound/split-rules";
import { policyField } from "@/pages/inbound/split-targets";
import { Button } from "@/shadcn-bridge/heroui/button";

export function PolicyTrial({
  policy,
  entries,
  members,
  targets,
  hits,
  onResult,
}: {
  policy: RoutePolicy;
  entries: PolicyEntry[];
  members: Member[];
  targets: InboundApiItem[];
  hits: SplitHit[];
  onResult: (value: SplitHit[]) => void;
}) {
  const [open, setOpen] = useState(false);
  const [error, setError] = useState("");
  const [running, setRunning] = useState(false);
  const request = useRef(0);
  const eligible = members.filter(
    (m) => m.enabled && entries.some((e) => e.activeIds.includes(m.id)),
  );
  const [trial, setTrial] = useState<SplitTrial>(() => ({
    memberId: eligible[0]?.id ?? 0,
    inboundId:
      entries.find((e) => e.activeIds.includes(eligible[0]?.id))?.id ?? 0,
    network: "tcp",
    target: "",
  }));
  const update = (patch: Partial<SplitTrial>) => {
    request.current++;
    setRunning(false);
    setError("");
    onResult([]);
    setTrial({ ...trial, ...patch });
  };
  const run = async () => {
    const ticket = ++request.current;

    setRunning(true);
    setError("");
    onResult([]);
    const res = await inspectRules(policy.splitRules, { id: policy.id }, trial);

    if (ticket !== request.current) return;
    setRunning(false);
    if (res.code !== 0) {
      setError(res.msg || "试算失败");

      return;
    }
    onResult(res.data.hits ?? []);
  };
  const entriesForMember = entries.filter((e) =>
    e.activeIds.includes(trial.memberId),
  );
  const uncertain = hits.some((h) => h.possible);

  return (
    <section className="my-4 overflow-hidden rounded-xl border border-divider bg-content1">
      <button
        aria-expanded={open}
        className="flex w-full items-center gap-2 px-4 py-3 text-left text-sm font-medium"
        type="button"
        onClick={() => {
          setOpen(!open);
          update({});
        }}
      >
        <Route className="text-primary" size={17} />
        试算去向
        <ChevronDown
          className={`ml-auto text-default-400 ${open ? "rotate-180" : ""}`}
          size={15}
        />
      </button>
      {open && (
        <div className="space-y-3 border-t border-divider p-4 text-sm">
          {!eligible.length ? (
            <p className="text-default-500">
              分配成员并为其开通支持独立身份的入口后，即可试算。
            </p>
          ) : (
            <>
              <form
                className="space-y-3"
                onSubmit={(e) => {
                  e.preventDefault();
                  void run();
                }}
              >
                <div className="grid min-w-0 grid-cols-2 gap-2 lg:grid-cols-[1fr_1.4fr_2fr_0.8fr_1fr]">
                  <label className="min-w-0 space-y-1 text-xs text-default-600">
                    <span>成员</span>
                    <select
                      className={policyField}
                      value={trial.memberId}
                      onChange={(e) => {
                        const memberId = Number(e.target.value);

                        update({
                          memberId,
                          inboundId:
                            entries.find((item) =>
                              item.activeIds.includes(memberId),
                            )?.id ?? 0,
                        });
                      }}
                    >
                      {eligible.map((m) => (
                        <option key={m.id} value={m.id}>
                          {m.username}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="min-w-0 space-y-1 text-xs text-default-600">
                    <span>实际入口</span>
                    <select
                      className={policyField}
                      value={trial.inboundId}
                      onChange={(e) =>
                        update({ inboundId: Number(e.target.value) })
                      }
                    >
                      {entriesForMember.map((item) => (
                        <option key={item.id} value={item.id}>
                          {targets.find((t) => t.id === item.id)?.name} #
                          {item.id}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="col-span-2 min-w-0 space-y-1 text-xs text-default-600 lg:col-span-1">
                    <span>目标域名或 IP</span>
                    <input
                      required
                      className={policyField}
                      placeholder="docs.example.com"
                      spellCheck={false}
                      value={trial.target}
                      onChange={(e) => update({ target: e.target.value })}
                    />
                  </label>
                  <label className="min-w-0 space-y-1 text-xs text-default-600">
                    <span>网络</span>
                    <select
                      className={policyField}
                      value={trial.network}
                      onChange={(e) =>
                        update({
                          network: e.target.value === "tcp" ? "tcp" : "udp",
                          protocol: "",
                        })
                      }
                    >
                      <option value="tcp">TCP</option>
                      <option value="udp">UDP</option>
                    </select>
                  </label>
                  <label className="min-w-0 space-y-1 text-xs text-default-600">
                    <span>目标端口</span>
                    <input
                      className={policyField}
                      max={65535}
                      min={1}
                      placeholder="选填"
                      type="number"
                      value={trial.port ?? ""}
                      onChange={(e) =>
                        update({
                          port: e.target.value
                            ? Number(e.target.value)
                            : undefined,
                        })
                      }
                    />
                  </label>
                </div>
                <details>
                  <summary className="cursor-pointer text-sm text-default-600">
                    识别协议与来源
                  </summary>
                  <div className="mt-2 grid gap-2 sm:grid-cols-3">
                    <select
                      aria-label="识别协议"
                      className={policyField}
                      value={trial.protocol ?? ""}
                      onChange={(e) =>
                        update({
                          protocol: e.target.value as SplitTrial["protocol"],
                        })
                      }
                    >
                      <option value="">未知协议</option>
                      {trial.network === "tcp" ? (
                        <>
                          <option value="http">HTTP</option>
                          <option value="tls">TLS</option>
                        </>
                      ) : (
                        <option value="quic">QUIC</option>
                      )}
                      <option value="bittorrent">BT</option>
                    </select>
                    <input
                      aria-label="来源 IP"
                      className={policyField}
                      placeholder="来源 IP"
                      value={trial.source ?? ""}
                      onChange={(e) => update({ source: e.target.value })}
                    />
                    <input
                      aria-label="来源端口"
                      className={policyField}
                      max={65535}
                      min={1}
                      placeholder="来源端口"
                      type="number"
                      value={trial.sourcePort ?? ""}
                      onChange={(e) =>
                        update({
                          sourcePort: e.target.value
                            ? Number(e.target.value)
                            : undefined,
                        })
                      }
                    />
                  </div>
                  <p className="mt-2 text-xs text-default-500">
                    按入口实际看到的来源填写，中转时可能是中转服务器。
                  </p>
                </details>
                <div className="flex items-center justify-between gap-2">
                  <p className="min-w-0 text-xs text-default-500">
                    只检查当前规则，不查询 DNS 或远程分类。
                  </p>
                  <Button
                    className="shrink-0"
                    color="primary"
                    isLoading={running}
                    size="sm"
                    type="submit"
                  >
                    试算
                  </Button>
                </div>
              </form>
              {error && (
                <p className="text-sm text-danger" role="alert">
                  {error}
                </p>
              )}
              {!!hits.length && (
                <div
                  className="space-y-2 rounded-lg bg-default-50 p-3"
                  role="status"
                >
                  <strong>
                    {uncertain
                      ? "无法唯一判断"
                      : hits[0].position
                        ? "确定命中"
                        : "走默认去向"}
                  </strong>
                  {hits.map((h) => {
                    const rule = h.position
                      ? policy.splitRules[h.position - 1]
                      : undefined;
                    const name = rule
                      ? exitName(rule, targets)
                      : (targets.find((t) => t.id === policy.outboundId)
                          ?.name ?? (policy.outboundId ? "出口缺失" : "直连"));

                    return (
                      <div key={h.position} className="break-all">
                        <p
                          className={
                            h.possible
                              ? "text-default-600"
                              : "font-medium text-primary"
                          }
                        >
                          {h.possible
                            ? "可能先匹配 "
                            : uncertain
                              ? "否则 "
                              : ""}
                          {h.position ? `第 ${h.position} 条` : "默认"} → {name}
                        </p>
                        <p className="text-xs leading-5 text-default-500">
                          {h.reason}
                        </p>
                      </div>
                    );
                  })}
                </div>
              )}
            </>
          )}
        </div>
      )}
    </section>
  );
}
