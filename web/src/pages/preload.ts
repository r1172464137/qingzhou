import {
  getInboundList,
  getKernelCapabilities,
  getKernelList,
  getNodeGroups,
  getNodeList,
  getRemoteSources,
  getSubscriptions,
  getSubTemplates,
} from "@/api";
import { getMembers } from "@/api/members";
import { getPolicyEntries, getRoutePolicies } from "@/api/routing-policies";
import { seedPage } from "@/hooks/use-cached-state";
import { toPolicies, toPolicyData } from "@/pages/policies/policy-data";
import { serverOrder, toServerRows } from "@/pages/servers/helpers";
import { getToken } from "@/utils/session";

/**
 * Reads the main pages' lists once after sign-in, so that their first visit
 * shows them at once like every later one. The pages still reload when opened.
 */
export async function preloadLists() {
  const token = getToken();
  const answers = await Promise.all([
    getKernelCapabilities(),
    getNodeList(),
    getKernelList(),
    getInboundList(),
    getRemoteSources(),
    getNodeGroups(),
    getMembers(),
    getSubscriptions(),
    getSubTemplates(),
    getRoutePolicies(),
    getPolicyEntries(),
  ]);

  // Not for whoever signed in meanwhile, and no page with half its data.
  if (token !== getToken() || answers.some((res) => res.code !== 0)) return;
  const [
    { data: caps },
    nodeRes,
    kernelRes,
    inboundRes,
    sourceRes,
    { data: groups },
    { data: members },
    { data: subs },
    templateRes,
    policyRes,
    entryRes,
  ] = answers;
  const nodes = nodeRes.data ?? [];
  const kernels = kernelRes.data ?? [];
  const inbounds = inboundRes.data ?? [];
  const sources = sourceRes.data ?? [];
  const servers = toServerRows(nodes);

  seedPage("node", { nodes: servers, order: serverOrder(servers) });
  seedPage("kernels", { caps, nodes, kernels });
  seedPage("inbound", { caps, nodes, kernels, inbounds, sources });
  seedPage("subscription", {
    subs: subs.items,
    regions: subs.regions,
    ruleGroups: subs.ruleGroups,
    groups: groups.items,
    accounts: members,
    policies: toPolicies(policyRes.data),
    templates: templateRes.data ?? [],
    inbounds,
    sources,
    kernels,
  });
  seedPage("policies", {
    data: toPolicyData({
      policies: policyRes.data,
      members,
      inbounds,
      caps,
      entries: entryRes.data,
    }),
  });
}
