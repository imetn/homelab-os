import { tr } from "../../i18n/index.ts";
import type { ApRadioNode, ClientDevice, NetworkSnapshot } from "../../types/network";
import { phoneTree } from "../../components/observe/topologyLayout";
import { maskPublicIp } from "../../lib/privacy";
import {
  buildBuckets,
  formatClientLinkTag,
  measuredRates,
  type BuildGraphInput,
  type LivingBucketModel,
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
  isSwitch?: boolean;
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
  const switchNodes = (snap.switchNodes ?? []).filter((sw) => sw.online);
  if (apNodes.length === 0 && switchNodes.length === 0) {
    return { apBranches: [] as ApBranchModel[], directBuckets: buildBuckets(wirelessClients, groupBy), promotedSwitchMacs: new Set<string>() };
  }

  const clientsByAp = new Map<string, ClientDevice[]>();
  const unassigned: ClientDevice[] = [];
  const apIds = new Set(apNodes.map((a) => a.id));
  const swIds = new Set(switchNodes.map((s) => s.id));

  for (const c of wirelessClients) {
    if (c.uplinkNodeId && (apIds.has(c.uplinkNodeId) || swIds.has(c.uplinkNodeId))) {
      const list = clientsByAp.get(c.uplinkNodeId) ?? [];
      list.push(c);
      clientsByAp.set(c.uplinkNodeId, list);
    } else {
      unassigned.push(c);
    }
  }

  const promotedSwitchMacs = new Set<string>();
  const switchBranches: ApBranchModel[] = [];
  const childSwitchesByParent = new Map<string, typeof switchNodes>();
  const attachedChildIds = new Set<string>();

  if (groupBy === "link") {
    for (const sw of switchNodes) {
      if (sw.uplinkNode && swIds.has(sw.uplinkNode) && sw.uplinkNode !== sw.id) {
        const childClients = clientsByAp.get(sw.id) ?? [];
        if (childClients.length > 0) {
          const list = childSwitchesByParent.get(sw.uplinkNode) ?? [];
          list.push(sw);
          childSwitchesByParent.set(sw.uplinkNode, list);
          attachedChildIds.add(sw.id);
          if (sw.mac) promotedSwitchMacs.add(sw.mac.toLowerCase());
        }
      }
    }
  }

  for (const sw of switchNodes) {
    if (attachedChildIds.has(sw.id)) continue;
    const directClients = (clientsByAp.get(sw.id) ?? []).filter(
      (c) => !promotedSwitchMacs.has(c.mac.toLowerCase()),
    );
    const childSwitches = childSwitchesByParent.get(sw.id) ?? [];
    const childAllClients = childSwitches.flatMap((csw) => clientsByAp.get(csw.id) ?? []);
    const allSwClients = [...directClients, ...childAllClients];
    if (allSwClients.length === 0) continue;
    if (sw.mac) promotedSwitchMacs.add(sw.mac.toLowerCase());

    const totalRates = measuredRates(allSwClients);
    const matchedClient = snap.clients.find(
      (c) => (sw.mac && c.mac.toLowerCase() === sw.mac.toLowerCase()) || c.id === sw.id,
    );

    const buckets: LivingBucketModel[] = [];
    if (directClients.length > 0) {
      const directRates = measuredRates(directClients);
      buckets.push({
        key: `${sw.id}:wired`,
        label: childSwitches.length > 0
          ? tr("直连端口 ({0})", directClients.length)
          : tr("交换机有线 ({0})", directClients.length),
        badge: "ETH",
        icon: "wired",
        color: "var(--u5-blue)",
        clients: directClients,
        ...directRates,
      });
    }
    for (const csw of childSwitches) {
      const cClients = clientsByAp.get(csw.id) ?? [];
      if (cClients.length === 0) continue;
      const cRates = measuredRates(cClients);
      buckets.push({
        key: `${csw.id}:wired`,
        label: `${csw.name} (${cClients.length})`,
        badge: csw.uplinkPort ? tr("级联 {0}", csw.uplinkPort) : tr("级联交换机"),
        icon: "switch",
        color: "var(--u5-blue)",
        clients: cClients,
        ...cRates,
      });
    }

    switchBranches.push({
      ap: {
        id: sw.id,
        name: sw.name,
        model: sw.model || "Managed Switch",
        location: sw.uplinkPort ? `${sw.location || tr("网管交换机")} · 上联 ${sw.uplinkPort}` : sw.location || tr("网管交换机"),
        ip: sw.ip || "",
        mac: sw.mac || "",
        backhaul: sw.uplinkPort ? `上联 ${sw.uplinkPort}` : "有线",
        channel5g: "",
        channel24g: "",
        clients5g: 0,
        clients24g: 0,
        clientsIot: 0,
        clientsWired: allSwClients.length,
        online: sw.online,
      },
      clientId: matchedClient?.id,
      clients: allSwClients,
      buckets,
      ...totalRates,
      isMesh: false,
      isSwitch: true,
    });
  }

  const apBranches: ApBranchModel[] = [
    ...switchBranches,
    ...apNodes.map((ap, idx) => {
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
    }),
  ];

  return { apBranches, directBuckets: buildBuckets(unassigned, groupBy), promotedSwitchMacs };
}

function computeTreeLayout(
  wiredDirect: ClientDevice[],
  directBuckets: LivingBucketModel[],
  apBranches: ApBranchModel[],
  collapsed: Record<string, boolean>,
  metrics: LayoutMetrics,
) {
  let cursor = metrics.startCursor;
  const anchorPositions: number[] = [];

  const hasWired = wiredDirect.length > 0 && !collapsed.gateway;
  const wiredVisible = hasWired && !collapsed["router-wired"] ? wiredDirect : [];
  let wiredCenter = cursor;
  const wiredLeafPositions: number[] = [];
  if (hasWired) {
    const blockSpan = (Math.max(1, wiredVisible.length) - 1) * metrics.pitch;
    wiredCenter = cursor + blockSpan / 2;
    anchorPositions.push(wiredCenter);
    for (let i = 0; i < wiredVisible.length; i++) wiredLeafPositions.push(cursor + i * metrics.pitch);
    cursor += blockSpan + metrics.pitch + metrics.wiredGap;
  }

  const directLayouts: BucketLayout[] = [];
  if (!collapsed.gateway && directBuckets.length > 0) {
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
  }

  const apLayouts: ApLayout[] = [];
  if (!collapsed.gateway && apBranches.length > 0) {
    for (const branch of apBranches) {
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
      apLayouts.push({ branch, center, bucketLayouts });
      anchorPositions.push(center);
      cursor += metrics.apGap - metrics.ssidGap;
    }
  }

  return { hasWired, wiredVisible, wiredCenter, wiredLeafPositions, directLayouts, apLayouts, anchorPositions, cursor };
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
    kind: branch.isSwitch ? "network-switch" : branch.isMesh ? "mesh" : "ap",
    rxMbps: branch.rxMbps,
    txMbps: branch.txMbps,
    online: branch.ap.online,
    clientId: branch.clientId,
    collapsibleKey: branch.ap.id,
    collapsedCount: branch.clients.length,
  };
}

function makeClientNode(c: ClientDevice, x: number, y: number, withLinkSubtitle: boolean): TopoNode {
  return {
    id: c.id,
    x,
    y,
    title: c.alias || c.name,
    ...(withLinkSubtitle || c.switchPort ? { subtitle: formatClientLinkTag(c) } : {}),
    kind: c.kind,
    rxMbps: c.rxMbps,
    txMbps: c.txMbps,
    online: c.online,
    clientId: c.id,
  };
}

function buildOrientedGraph(input: BuildGraphInput, isVertical: boolean) {
  const { snap, groupBy, livingGroups, wiredDirect, bedroomClients, onlineCount, collapsed, narrow, maskWanIp } = input;
  const outNodes: TopoNode[] = [];
  const outEdges: TopoEdge[] = [];
  const totalDown = snap.router.wan1DownMbps;
  const totalUp = snap.router.wan1UpMbps;
  const { rxMbps: wiredDown, txMbps: wiredUp } = measuredRates(wiredDirect);

  const allWireless = [...livingGroups.flatMap((g) => g.clients), ...bedroomClients];
  const { apBranches, directBuckets, promotedSwitchMacs } = partitionByApNodes(snap, allWireless, groupBy);
  const filteredWiredDirect = promotedSwitchMacs.size > 0
    ? wiredDirect.filter((c) => !promotedSwitchMacs.has(c.mac.toLowerCase()))
    : wiredDirect;
  const hasAp = apBranches.length > 0;

  const padH = narrow ? 32 : 50;
  const ssidGapH = narrow ? 0 : 30;
  const layout = computeTreeLayout(
    filteredWiredDirect,
    directBuckets,
    apBranches,
    collapsed,
    isVertical
      ? { pitch: 148, ssidGap: 48, apGap: 64, wiredGap: 64, startCursor: 96 }
      : { pitch: groupBy === "type" ? 106 : 94, ssidGap: ssidGapH, apGap: narrow ? 8 : 46, wiredGap: ssidGapH, startCursor: padH + 18 },
  );

  const canvasWDesktop = isVertical ? (collapsed.gateway ? 680 : Math.max(820, Math.round(layout.cursor + 96))) : 0;
  const canvasHDesktop = isVertical
    ? collapsed.gateway ? 360 : hasAp ? 790 : 640
    : collapsed.gateway ? 360 : Math.max(460, Math.round(layout.cursor + padH));

  const rootSpan = isVertical ? canvasWDesktop : canvasHDesktop;
  const middle =
    collapsed.gateway || layout.anchorPositions.length === 0
      ? rootSpan / 2
      : Math.round((Math.min(...layout.anchorPositions) + Math.max(...layout.anchorPositions)) / 2);
  // A branch almost level with the gateway gets a straight link, not a slightly bent one.
  const rootPos = layout.anchorPositions.find((p) => !collapsed.gateway && Math.abs(p - middle) <= 16) ?? middle;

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

  const gwPos = pt(isVertical ? 204 : 310, rootPos);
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

  const wanLines = snap.router.wanLines ?? [];
  if (wanLines.length > 1) {
    const step = isVertical ? 156 : 104;
    const totalSpan = (wanLines.length - 1) * step;
    const startSpread = Math.max(isVertical ? 96 : 64, rootPos - totalSpan / 2);
    wanLines.forEach((wl, idx) => {
      const ispPos = pt(isVertical ? 58 : 92, startSpread + idx * step);
      const shortIsp =
        wl.carrierId === "telecom"
          ? tr("电信")
          : wl.carrierId === "unicom"
            ? tr("联通")
            : wl.carrierId === "mobile"
              ? tr("移动")
              : wl.isp || "WAN";
      const ispNode: TopoNode = {
        id: `isp-${wl.iface}`,
        ...ispPos,
        title: `${wl.label} · ${shortIsp}`,
        subtitle: wl.ip ? maskPublicIp(wl.ip, Boolean(maskWanIp)) : wl.device.toUpperCase(),
        kind: "isp",
        carrierId: wl.carrierId || snap.router.ispCarrierId,
        rxMbps: wl.rxMbps,
        txMbps: wl.txMbps,
        online: wl.online,
      };
      outNodes.push(ispNode);
      pushEdge(`e-isp-${wl.iface}-gw`, ispNode, gw, isVertical ? 34 : 30, isVertical ? 34 : 46, wl.rxMbps, wl.txMbps);
    });
    outNodes.push(gw);
  } else {
    const ispPos = pt(isVertical ? 58 : 92, rootPos);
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
    outNodes.push(isp, gw);
    pushEdge("e-isp-gw", isp, gw, isVertical ? 34 : 30, isVertical ? 34 : 46, totalDown, totalUp);
  }

  const apDepth = isVertical ? 374 : 555;
  const directSsidDepth = isVertical ? 374 : hasAp ? 795 : 590;
  const apSsidDepth = isVertical ? 540 : 795;
  const directLeafDepth = isVertical ? 560 : hasAp ? 1075 : 880;
  const apLeafDepth = isVertical ? 716 : 1075;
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
    if (layout.hasWired) {
      const wp = pt(directSsidDepth, layout.wiredCenter);
      const wiredNode = makeWiredNode(wp.x, wp.y, filteredWiredDirect.length, wiredDown, wiredUp);
      outNodes.push(wiredNode);
      pushEdge(isVertical ? "e-gw-wired-v" : "e-gw-wired", gw, wiredNode, gwOut, ssidIn, wiredDown, wiredUp);
      appendLeaves(wiredNode, layout.wiredVisible, layout.wiredLeafPositions, directLeafDepth, isVertical ? "e-wv-" : "e-w-", false);
    }

    for (const dl of layout.directLayouts) {
      const sp = pt(directSsidDepth, dl.center);
      const ssidNode = makeSsidNode(sp.x, sp.y, dl.group, true);
      outNodes.push(ssidNode);
      pushEdge(`e-gw-${dl.group.key}`, gw, ssidNode, gwOut, ssidIn, dl.group.rxMbps, dl.group.txMbps);
      appendLeaves(ssidNode, dl.visibleClients, dl.leafPositions, directLeafDepth, isVertical ? "e-dv-" : "e-d-", groupBy === "type");
    }

    for (const { branch, center, bucketLayouts } of layout.apLayouts) {
      const apPos = pt(apDepth, center);
      const apNode = makeApNode(branch, apPos.x, apPos.y);
      outNodes.push(apNode);
      pushEdge(`e-gw-${branch.ap.id}`, gw, apNode, gwOut, isVertical ? 38 : 30, branch.rxMbps, branch.txMbps, branch.isMesh);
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
      : { canvasW: Math.min(1220, right + 135), canvasH: canvasHDesktop };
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
