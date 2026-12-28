import { tr } from "../../i18n/index.ts";
import type { ApRadioNode, ClientDevice, NetworkSnapshot } from "../../types/network";
import { phoneTree } from "../../components/observe/topologyLayout";
import {
  buildBuckets,
  formatClientLinkTag,
  groupBySwitch,
  measuredRates,
  switchClients,
  type BuildGraphInput,
  type LivingBucketModel,
  type SwitchBranchModel,
  type TopoEdge,
  type TopoNode,
  type TopologyGroupBy,
} from "./topologyTypes";

interface ApBranchModel {
  ap: ApRadioNode;
  clientId?: string;
  clients: ClientDevice[];
  buckets: LivingBucketModel[];
  rxMbps?: number;
  txMbps?: number;
  isMesh: boolean;
}

interface BucketLayout {
  group: LivingBucketModel;
  center: number;
  leafPositions: number[];
  visibleClients: ClientDevice[];
}

interface ApLayout {
  branch: ApBranchModel;
  center: number;
  bucketLayouts: BucketLayout[];
  parentId: string;
}

interface SwitchLayout {
  branch: SwitchBranchModel<ApBranchModel>;
  level: number;
  center: number;
  parentId: string;
}

interface LayoutMetrics {
  pitch: number;
  ssidGap: number;
  apGap: number;
  wiredGap: number;
  startCursor: number;
}

function partitionByApNodes(
  snap: NetworkSnapshot,
  wirelessClients: ClientDevice[],
  groupBy: TopologyGroupBy,
) {
  const apNodes = snap.apNodes ?? [];
  if (apNodes.length === 0) {
    return { apBranches: [] as ApBranchModel[], directBuckets: buildBuckets(wirelessClients, groupBy) };
  }

  const clientsByAp = new Map<string, ClientDevice[]>();
  const unassigned: ClientDevice[] = [];
  const apIds = new Set(apNodes.map((a) => a.id));

  for (const c of wirelessClients) {
    if (c.uplinkNodeId && apIds.has(c.uplinkNodeId)) {
      const list = clientsByAp.get(c.uplinkNodeId) ?? [];
      list.push(c);
      clientsByAp.set(c.uplinkNodeId, list);
    } else {
      unassigned.push(c);
    }
  }

  const apBranches: ApBranchModel[] = apNodes.map((ap, idx) => {
    const clients = clientsByAp.get(ap.id) ?? [];
    const buckets = buildBuckets(clients, groupBy).map((b) => ({
      ...b,
      key: idx === 0 ? b.key : `${ap.id}:${b.key}`,
    }));
    const rates = measuredRates(clients);
    const matchedClient = snap.clients.find(
      (c) => (ap.mac && c.mac.toLowerCase() === ap.mac.toLowerCase()) || c.id === ap.id,
    );
    const isMesh = /mesh|无线/i.test(`${ap.model} ${ap.backhaul}`);
    return { ap, clientId: matchedClient?.id, clients, buckets, ...rates, isMesh };
  });

  return { apBranches, directBuckets: buildBuckets(unassigned, groupBy) };
}

const switchLevels = (branches: SwitchBranchModel<ApBranchModel>[]): number =>
  branches.reduce((max, b) => Math.max(max, 1 + switchLevels(b.children)), 0);

/** Halfway between the outermost children, or level with a child that is almost there, so its link is straight. */
function centerOf(anchors: number[]): number {
  const middle = Math.round((Math.min(...anchors) + Math.max(...anchors)) / 2);
  return anchors.find((p) => Math.abs(p - middle) <= 16) ?? middle;
}

function computeTreeLayout(
  wiredDirect: ClientDevice[],
  directBuckets: LivingBucketModel[],
  tree: ReturnType<typeof groupBySwitch<ApBranchModel>>,
  collapsed: Record<string, boolean>,
  metrics: LayoutMetrics,
) {
  let cursor = metrics.startCursor;
  const anchorPositions: number[] = [];

  const hasWired = wiredDirect.length > 0 && !collapsed.gateway;
  const wiredVisible = hasWired && !collapsed["router-wired"] ? wiredDirect : [];
  let wired: { parentId: string; center: number } | null = null;
  const wiredLeafPositions: number[] = [];
  const directLayouts: BucketLayout[] = [];
  const apLayouts: ApLayout[] = [];
  const switchLayouts: SwitchLayout[] = [];

  const placeWired = (parentId: string): number[] => {
    if (!hasWired) return [];
    const blockSpan = (Math.max(1, wiredVisible.length) - 1) * metrics.pitch;
    const center = cursor + blockSpan / 2;
    wired = { parentId, center };
    for (let i = 0; i < wiredVisible.length; i++) wiredLeafPositions.push(cursor + i * metrics.pitch);
    cursor += blockSpan + metrics.pitch + metrics.wiredGap;
    return [center];
  };

  const placeAp = (branch: ApBranchModel, parentId: string): number => {
    const start = cursor;
    const bucketLayouts: BucketLayout[] = [];
    if (!collapsed[branch.ap.id] && branch.buckets.length > 0) {
      for (const g of branch.buckets) {
        const vis = collapsed[g.key] ? [] : g.clients;
        const blockSpan = (Math.max(1, vis.length) - 1) * metrics.pitch;
        bucketLayouts.push({
          group: g,
          center: cursor + blockSpan / 2,
          leafPositions: vis.map((_, i) => cursor + i * metrics.pitch),
          visibleClients: vis,
        });
        cursor += blockSpan + metrics.pitch + metrics.ssidGap;
      }
    } else {
      cursor += metrics.pitch + metrics.ssidGap;
    }
    const center = (start + Math.max(start, cursor - metrics.pitch - metrics.ssidGap)) / 2;
    apLayouts.push({ branch, center, bucketLayouts, parentId });
    cursor += metrics.apGap - metrics.ssidGap;
    return center;
  };

  const placeSwitch = (branch: SwitchBranchModel<ApBranchModel>, level: number, parentId: string): number => {
    const start = cursor;
    const anchors = collapsed[branch.key]
      ? []
      : [
          ...branch.children.map((child) => placeSwitch(child, level + 1, branch.key)),
          ...(branch.hostsWired ? placeWired(branch.key) : []),
          ...branch.apBranches.map((ap) => placeAp(ap, branch.key)),
        ];
    if (anchors.length === 0) cursor += metrics.pitch + metrics.apGap;
    const center = anchors.length > 0 ? centerOf(anchors) : start;
    switchLayouts.push({ branch, level, center, parentId });
    return center;
  };

  if (!collapsed.gateway) {
    if (tree.wiredAtRoot) anchorPositions.push(...placeWired("gateway"));
    for (const g of directBuckets) {
      const vis = collapsed[g.key] ? [] : g.clients;
      const blockSpan = (Math.max(1, vis.length) - 1) * metrics.pitch;
      const center = cursor + blockSpan / 2;
      directLayouts.push({
        group: g,
        center,
        leafPositions: vis.map((_, i) => cursor + i * metrics.pitch),
        visibleClients: vis,
      });
      anchorPositions.push(center);
      cursor += blockSpan + metrics.pitch + metrics.ssidGap;
    }
    for (const branch of tree.switchBranches) anchorPositions.push(placeSwitch(branch, 0, "gateway"));
    for (const branch of tree.rootAps) anchorPositions.push(placeAp(branch, "gateway"));
  }

  return {
    wired: wired as { parentId: string; center: number } | null,
    wiredVisible, wiredLeafPositions, directLayouts, apLayouts, switchLayouts, anchorPositions, cursor,
  };
}

function makeWiredNode(x: number, y: number, count: number, rxMbps?: number, txMbps?: number): TopoNode {
  return {
    id: "ssid-router-wired",
    x,
    y,
    title: tr("有线直连 (ETH)"),
    badge: tr("有线直连 (ETH)"),
    badgeColor: "var(--u5-blue)",
    badgeIcon: "wired",
    kind: "ssid",
    rxMbps,
    txMbps,
    online: true,
    collapsibleKey: "router-wired",
    collapsedCount: count,
  };
}

function makeSsidNode(x: number, y: number, group: LivingBucketModel, online: boolean): TopoNode {
  return {
    id: `ssid-${group.key}`,
    x,
    y,
    title: group.label,
    badge: group.label,
    badgeColor: group.color,
    badgeIcon: group.icon,
    kind: "ssid",
    rxMbps: group.rxMbps,
    txMbps: group.txMbps,
    online,
    collapsibleKey: group.key,
    collapsedCount: group.clients.length,
  };
}

function makeApNode(branch: ApBranchModel, x: number, y: number): TopoNode {
  return {
    id: branch.ap.id,
    x,
    y,
    title: branch.ap.name || branch.ap.id,
    subtitle: branch.ap.location || undefined,
    kind: branch.isMesh ? "mesh" : "ap",
    rxMbps: branch.rxMbps,
    txMbps: branch.txMbps,
    online: branch.ap.online,
    clientId: branch.clientId,
    collapsibleKey: branch.ap.id,
    collapsedCount: branch.clients.length,
  };
}

function makeSwitchNode(branch: SwitchBranchModel<ApBranchModel>, wiredDirect: ClientDevice[], x: number, y: number): TopoNode {
  const clients = switchClients(branch, wiredDirect);
  return {
    id: branch.key,
    x,
    y,
    title: branch.sw.name,
    kind: "switch",
    ...measuredRates(clients),
    online: true,
    collapsibleKey: branch.key,
    collapsedCount: clients.length,
  };
}

function makeClientNode(c: ClientDevice, x: number, y: number, withLinkSubtitle: boolean): TopoNode {
  return {
    id: c.id,
    x,
    y,
    title: c.alias || c.name,
    ...(withLinkSubtitle ? { subtitle: formatClientLinkTag(c) } : {}),
    kind: c.kind,
    rxMbps: c.rxMbps,
    txMbps: c.txMbps,
    online: c.online,
    clientId: c.id,
  };
}

function buildOrientedGraph(input: BuildGraphInput, isVertical: boolean) {
  const { snap, groupBy, livingGroups, wiredDirect, bedroomClients, onlineCount, collapsed, narrow } = input;
  const outNodes: TopoNode[] = [];
  const outEdges: TopoEdge[] = [];
  const totalDown = snap.router.wan1DownMbps;
  const totalUp = snap.router.wan1UpMbps;
  const { rxMbps: wiredDown, txMbps: wiredUp } = measuredRates(wiredDirect);

  const allWireless = [...livingGroups.flatMap((g) => g.clients), ...bedroomClients];
  const { apBranches, directBuckets } = partitionByApNodes(snap, allWireless, groupBy);
  const hasAp = apBranches.length > 0;
  // phoneTree only knows the tiers without switches; phones show them in MobileTopologyTree.
  const tree = groupBySwitch(narrow ? [] : snap.switches, apBranches);
  const levels = collapsed.gateway ? 0 : switchLevels(tree.switchBranches);
  const shift = levels * (isVertical ? 130 : 170);

  const padH = narrow ? 32 : 50;
  const ssidGapH = narrow ? 0 : 30;
  const layout = computeTreeLayout(
    wiredDirect,
    directBuckets,
    tree,
    collapsed,
    isVertical
      ? { pitch: 148, ssidGap: 48, apGap: 64, wiredGap: 64, startCursor: 96 }
      : { pitch: groupBy === "type" ? 106 : 94, ssidGap: ssidGapH, apGap: narrow ? 8 : 46, wiredGap: ssidGapH, startCursor: padH + 18 },
  );

  const canvasWDesktop = isVertical ? (collapsed.gateway ? 680 : Math.max(820, Math.round(layout.cursor + 96))) : 0;
  const canvasHDesktop = isVertical
    ? collapsed.gateway ? 360 : (hasAp ? 790 : 640) + shift
    : collapsed.gateway ? 360 : Math.max(460, Math.round(layout.cursor + padH));

  const rootSpan = isVertical ? canvasWDesktop : canvasHDesktop;
  // A branch almost level with the gateway gets a straight link, not a slightly bent one.
  const rootPos =
    collapsed.gateway || layout.anchorPositions.length === 0 ? rootSpan / 2 : centerOf(layout.anchorPositions);

  const pt = (depth: number, spread: number) => (isVertical ? { x: spread, y: depth } : { x: depth, y: spread });
  const pushEdge = (
    id: string,
    from: TopoNode,
    to: TopoNode,
    fromOff: number,
    toOff: number,
    rxMbps?: number,
    txMbps?: number,
    isWirelessMesh?: boolean,
  ) => {
    outEdges.push({
      id,
      from: from.id,
      to: to.id,
      x1: isVertical ? from.x : from.x + fromOff,
      y1: isVertical ? from.y + fromOff : from.y - 14,
      x2: isVertical ? to.x : to.x - toOff,
      y2: isVertical ? to.y - toOff : to.y - 14,
      rxMbps,
      txMbps,
      ...(isWirelessMesh !== undefined ? { isWirelessMesh } : {}),
    });
  };

  const gwDepth = isVertical ? 204 : 310;
  const ispPos = pt(isVertical ? 58 : 92, rootPos);
  const gwPos = pt(gwDepth, rootPos);
  const isp: TopoNode = {
    id: "isp",
    ...ispPos,
    title: "Internet (WAN)",
    kind: "isp",
    carrierId: snap.router.ispCarrierId,
    rxMbps: totalDown,
    txMbps: totalUp,
    online: snap.wanOnline,
  };
  const gw: TopoNode = {
    id: "gateway",
    ...gwPos,
    title: snap.router.model ? snap.router.model.split(" ")[0] : tr("主路由"),
    kind: "gateway",
    rxMbps: totalDown,
    txMbps: totalUp,
    online: true,
    collapsibleKey: "gateway",
    collapsedCount: onlineCount,
  };
  outNodes.push(isp, gw);
  pushEdge("e-isp-gw", isp, gw, isVertical ? 34 : 30, isVertical ? 34 : 46, totalDown, totalUp);

  const apDepth = (isVertical ? 374 : 555) + shift;
  const directSsidDepth = (isVertical ? 374 : hasAp ? 795 : 590) + shift;
  const apSsidDepth = (isVertical ? 540 : 795) + shift;
  const directLeafDepth = (isVertical ? 560 : hasAp ? 1075 : 880) + shift;
  const apLeafDepth = (isVertical ? 716 : 1075) + shift;
  const gwOut = isVertical ? 52 : 56;
  const ssidIn = isVertical ? 26 : 84;
  const ssidOut = isVertical ? 38 : 84;

  const appendLeaves = (
    parent: TopoNode,
    clients: ClientDevice[],
    positions: number[],
    leafDepth: number,
    edgePrefix: string,
    withSubtitle: boolean,
  ) => {
    clients.forEach((c, idx) => {
      const pos = pt(leafDepth, positions[idx]);
      const leaf = makeClientNode(c, pos.x, pos.y, withSubtitle);
      outNodes.push(leaf);
      pushEdge(`${edgePrefix}${c.id}`, parent, leaf, ssidOut, 34, c.rxMbps, c.txMbps);
    });
  };

  if (!collapsed.gateway) {
    const parents = new Map<string, { node: TopoNode; out: number }>([["gateway", { node: gw, out: gwOut }]]);
    // Children were laid out first, so walk back from the gateway outwards.
    for (const { branch, level, center, parentId } of [...layout.switchLayouts].reverse()) {
      const sp = pt(gwDepth + ((level + 1) * (apDepth - gwDepth)) / (levels + 1), center);
      const node = makeSwitchNode(branch, wiredDirect, sp.x, sp.y);
      const parent = parents.get(parentId)!;
      parents.set(node.id, { node, out: isVertical ? 54 : 36 });
      outNodes.push(node);
      pushEdge(`e-${node.id}`, parent.node, node, parent.out, isVertical ? 38 : 30, node.rxMbps, node.txMbps);
    }

    if (layout.wired) {
      const wp = pt(directSsidDepth, layout.wired.center);
      const parent = parents.get(layout.wired.parentId)!;
      const wiredNode = makeWiredNode(wp.x, wp.y, wiredDirect.length, wiredDown, wiredUp);
      outNodes.push(wiredNode);
      pushEdge(isVertical ? "e-gw-wired-v" : "e-gw-wired", parent.node, wiredNode, parent.out, ssidIn, wiredDown, wiredUp);
      appendLeaves(wiredNode, layout.wiredVisible, layout.wiredLeafPositions, directLeafDepth, isVertical ? "e-wv-" : "e-w-", false);
    }

    for (const dl of layout.directLayouts) {
      const sp = pt(directSsidDepth, dl.center);
      const ssidNode = makeSsidNode(sp.x, sp.y, dl.group, true);
      outNodes.push(ssidNode);
      pushEdge(`e-gw-${dl.group.key}`, gw, ssidNode, gwOut, ssidIn, dl.group.rxMbps, dl.group.txMbps);
      appendLeaves(ssidNode, dl.visibleClients, dl.leafPositions, directLeafDepth, isVertical ? "e-dv-" : "e-d-", groupBy === "type");
    }

    for (const { branch, center, bucketLayouts, parentId } of layout.apLayouts) {
      const parent = parents.get(parentId)!;
      const apPos = pt(apDepth, center);
      const apNode = makeApNode(branch, apPos.x, apPos.y);
      outNodes.push(apNode);
      pushEdge(`e-gw-${branch.ap.id}`, parent.node, apNode, parent.out, isVertical ? 38 : 30, branch.rxMbps, branch.txMbps, branch.isMesh);
      for (const sl of bucketLayouts) {
        const sp = pt(apSsidDepth, sl.center);
        const ssidNode = makeSsidNode(sp.x, sp.y, sl.group, branch.ap.online);
        outNodes.push(ssidNode);
        pushEdge(
          `e-ap-${branch.ap.id}-${sl.group.key}`,
          apNode,
          ssidNode,
          isVertical ? 54 : 36,
          isVertical ? 28 : 84,
          sl.group.rxMbps,
          sl.group.txMbps,
        );
        appendLeaves(ssidNode, sl.visibleClients, sl.leafPositions, apLeafDepth, "e-s-", groupBy === "type");
      }
    }
  }

  const right = outNodes.reduce((max, node) => Math.max(max, node.x), gw.x);
  const sized = narrow
    ? phoneTree(outNodes, outEdges, isVertical)
    : isVertical
      ? { canvasW: canvasWDesktop, canvasH: canvasHDesktop }
      : { canvasW: right + 135, canvasH: canvasHDesktop };
  return { nodes: outNodes, edges: outEdges, right, ...sized };
}

export function buildHorizontalGraph(input: BuildGraphInput) {
  return buildOrientedGraph(input, false);
}

export function buildVerticalGraph(input: BuildGraphInput) {
  return buildOrientedGraph(input, true);
}

export function buildTopologyGraph(input: BuildGraphInput) {
  return input.orientation === "horizontal" ? buildHorizontalGraph(input) : buildVerticalGraph(input);
}
