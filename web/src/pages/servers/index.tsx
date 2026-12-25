import type { InstallRequest } from "@/pages/nodes/kernel-panel";

import { useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { AnimatedPage } from "@/components/animated-page";
import { PageHeader, PageTabs } from "@/components/page-kit";
import NodePage from "@/pages/servers/server-list";
import { KernelsTab } from "@/pages/servers/kernels-tab";
import { NodeMonitorDetail } from "@/pages/servers/monitor";

type NodeTab = "nodes" | "kernels";

/** Where other pages send someone to install a kernel (route state). */
export interface NodeHubState {
  tab?: NodeTab;
  install?: InstallRequest;
  monitor?: number;
  kernel?: number;
}

const TAB_KEY = "qingzhou_node_tab";

function readTab(): NodeTab {
  try {
    const t = localStorage.getItem(TAB_KEY);

    return t === "kernels" ? t : "nodes";
  } catch {
    return "nodes"; // remembering the tab is only a convenience
  }
}

/** Servers and the kernels installed on them. */
export default function NodeHubPage() {
  const location = useLocation();
  const navigate = useNavigate();
  const state = (location.state ?? {}) as NodeHubState;
  const [tab, setTabState] = useState<NodeTab>(
    state.install ? "kernels" : (state.tab ?? readTab()),
  );
  const [install, setInstall] = useState<InstallRequest | null>(
    state.install ?? null,
  );
  // A node's 监控 replaces the list; the list stays mounted underneath.
  const [monitorNode, setMonitorNode] = useState<number | null>(
    state.monitor ?? null,
  );
  const [selectedKernel, setSelectedKernel] = useState(state.kernel);

  const setTab = (t: NodeTab | "sharing") => {
    if (t === "sharing") {
      navigate("/panel-sharing");

      return;
    }
    setSelectedKernel(undefined);
    setTabState(t);
    setMonitorNode(null);
    try {
      localStorage.setItem(TAB_KEY, t);
    } catch {
      // ignore
    }
  };

  // The request is consumed once; a reload must not reopen the dialog. It may
  // also come while the page is open, from the quick search.
  useEffect(() => {
    const request = location.state as NodeHubState | null;

    if (!request) return;
    if (request.install || request.tab)
      setTabState(request.install ? "kernels" : request.tab!);
    if (request.install) setInstall(request.install);
    setMonitorNode(request.monitor ?? null);
    setSelectedKernel(request.kernel);
    navigate(location.pathname + location.search, { replace: true });
  }, [location.state, location.pathname, navigate]);

  return (
    <AnimatedPage className="px-4 py-5 lg:px-7 lg:py-6">
      <PageHeader
        description={
          tab === "kernels"
            ? "管理各台服务器上的 Xray、sing-box 和 Snell"
            : "新建服务器后，在目标主机上执行安装命令即可接入 Agent"
        }
        title="服务器管理"
      />
      <PageTabs
        tabs={[
          { key: "nodes", label: "服务器" },
          { key: "kernels", label: "内核" },
          { key: "sharing", label: "面板共享" },
        ]}
        value={tab}
        onChange={setTab}
      />
      {tab === "kernels" ? (
        <KernelsTab
          focusKernel={selectedKernel}
          installRequest={install}
          onInstallRequestHandled={() => setInstall(null)}
        />
      ) : (
        <>
          {monitorNode !== null && (
            <NodeMonitorDetail
              key={monitorNode}
              nodeId={monitorNode}
              onBack={() => setMonitorNode(null)}
            />
          )}
          <div className={monitorNode !== null ? "hidden" : ""}>
            <NodePage
              embedded
              active={monitorNode === null}
              onOpenMonitor={setMonitorNode}
            />
          </div>
        </>
      )}
    </AnimatedPage>
  );
}
