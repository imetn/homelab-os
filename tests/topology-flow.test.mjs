import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let flow;
let stats;
let types;
let vite;
test.before(async () => {
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  flow = await vite.ssrLoadModule("/src/features/topology/flowTube.ts");
  types = await vite.ssrLoadModule("/src/features/topology/topologyTypes.ts");
  stats = await vite.ssrLoadModule("/src/features/clients/latencyStats.ts");
});
test.after(() => vite.close());

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), "utf8");
const edge = (from, to, x1, y1, x2, y2) => ({ id: `${from}-${to}`, from, to, x1, y1, x2, y2 });

test("topology tubes are evenly sampled and run on behind a device to its fork", () => {
  const [trunk, leaf] = flow.buildTubes([edge("isp", "gw", 0, 0, 100, 0), edge("gw", "tv", 160, 0, 400, 200)], false, 14);
  assert.equal(trunk.path.x.at(-1), 160);
  assert.equal(leaf.path.x.at(-1), 414);
  const gaps = Array.from({ length: leaf.path.count - 1 }, (_, i) =>
    Math.hypot(leaf.path.x[i + 1] - leaf.path.x[i], leaf.path.y[i + 1] - leaf.path.y[i]));
  assert.ok(Math.max(...gaps) - Math.min(...gaps) < 0.2);
});

test("tube width follows the rate, idle links have none, and both directions stay visible", () => {
  assert.equal(flow.tubeWidth(0), 0);
  const widths = [0.001, 0.1, 5, 500].map(flow.tubeWidth);
  assert.deepEqual([...widths].sort((a, b) => a - b), widths);
  assert.ok(widths[3] <= flow.TUBE_MAX_WIDTH);
  assert.equal(flow.uploadShare(1, 0), 0);
  assert.equal(flow.uploadShare(0, 1), 1);
  assert.equal(flow.uploadShare(100, 0.01), 0.15);
});

test("a very large tree keeps the particle count bounded", () => {
  const edges = Array.from({ length: 200 }, (_, i) => edge("gw", `c${i}`, 0, 0, 300, i * 90));
  const total = flow.particleCounts(flow.buildTubes(edges, false)).reduce((a, b) => a + b, 0);
  assert.ok(total <= flow.MAX_PARTICLES);
});

test("latency summary leaves lost packets out of the averages", () => {
  assert.deepEqual(stats.summarizeLatency([1, -1, 3, -1]), { received: 2, lossPct: 50, min: 1, avg: 2, max: 3 });
  assert.deepEqual(stats.summarizeLatency([]), { received: 0, lossPct: 0, min: 0, avg: 0, max: 0 });
});

test("the latency test and the topology controls stay reachable from the interface", () => {
  for (const shell of ["Desktop", "Mobile"]) assert.match(read(`src/features/clients/ClientDetail${shell}Shell.tsx`), /<LatencyTestButton/);
  assert.match(read("src/components/UniFiFlowTopology.tsx"), /<TopologyControls[^>]*onOrientationChange=\{setOrientation\}/);
});

test("wake-on-LAN is offered only for wired devices, once", () => {
  for (const shell of ["Desktop", "Mobile"]) assert.doesNotMatch(read(`src/features/clients/ClientDetail${shell}Shell.tsx`), /唤醒/);
  assert.match(read("src/components/control/DevicePauseControls.tsx"), /\{wired && \([\s\S]*网络唤醒/);
  assert.match(read("src/features/clients/ClientDetailView.tsx"), /wired=\{client\.band === "wired"\}/);
});

test("folded access points survive a reload and bad saved data falls back to the defaults", () => {
  const got = types.restoreCollapsed('{"ap:02:00:00:00:00:01":true,"cat-iot":false,"wired":"no"}');
  assert.equal(got["ap:02:00:00:00:00:01"], true);
  assert.equal(got["cat-iot"], false);
  assert.equal(got.wired, true);
  for (const bad of [null, "null", "{", "3"]) assert.deepEqual(types.restoreCollapsed(bad), types.COLLAPSED_DEFAULT);
});

test("turning the tree fits it whole, even right after a group was opened", () => {
  assert.match(read("src/components/UniFiFlowTopology.tsx"), /userPositioned\.current = false; anchor\.current = null; \}, \[orientation,/);
});

const homeWithSwitches = async (switches) => {
  const { createLiveBaseSnapshot, mergeLiveTelemetry } = await vite.ssrLoadModule("/src/engine/telemetryNormalize.ts");
  const ap = (id, n, sw) => ({ id, name: id, mac: `02:00:00:00:01:0${n}`, online: true, switch: sw });
  const client = (n, hostname, band, uplinkNode, rxMbps) =>
    ({ mac: `02:00:00:00:02:0${n}`, ip: `192.0.2.2${n}`, hostname, online: true, band, uplinkNode, rxMbps, txMbps: 0 });
  return mergeLiveTelemetry(createLiveBaseSnapshot(), {
    timestamp: 1000, system: { wanOnline: true }, switches,
    apNodes: [ap("main", 1, "sw-b"), ap("bedroom", 2, "sw-a"), ap("living", 3, "sw-a")],
    clients: [
      client(1, "desk", "wired", "router", 1), client(2, "phone", "5g", "main", 2),
      client(3, "hub", "wired", "bedroom", 4), client(4, "console", "wired", "living", 8),
    ],
  });
};
const SWITCHES = [{ id: "sw-a", name: "Switch A", uplinkNode: "router" }, { id: "sw-b", name: "Switch B", uplinkNode: "sw-a", wiredClients: true }];

test("switches from site.json sit between the gateway and what is plugged into them", async () => {
  const graph = await vite.ssrLoadModule("/src/features/topology/topologyGraph.ts");
  const draw = (snap, orientation, collapsed = {}) => graph.buildTopologyGraph({
    snap, groupBy: "type", ...graph.groupTopologyClients(snap.clients, "type"), onlineCount: 4, collapsed, narrow: false, orientation,
  });
  const snap = await homeWithSwitches(SWITCHES);
  for (const orientation of ["horizontal", "vertical"]) {
    const { nodes, edges, canvasW, canvasH } = draw(snap, orientation);
    const parent = Object.fromEntries(edges.map((e) => [e.to, e.from]));
    assert.equal(parent["switch:sw-a"], "gateway");
    assert.equal(parent["switch:sw-b"], "switch:sw-a");
    assert.equal(parent.main, "switch:sw-b");
    assert.equal(parent["ssid-router-wired"], "switch:sw-b");
    assert.equal(parent.bedroom, "switch:sw-a");
    assert.equal(parent.living, "switch:sw-a");
    const byId = new Map(nodes.map((n) => [n.id, n]));
    assert.equal(byId.size, nodes.length);
    assert.equal(byId.get("switch:sw-a").rxMbps, 15);
    assert.equal(byId.get("switch:sw-b").rxMbps, 3);
    const depth = (id) => byId.get(id)[orientation === "horizontal" ? "x" : "y"];
    assert.ok(depth("gateway") < depth("switch:sw-a") && depth("switch:sw-a") < depth("switch:sw-b") && depth("switch:sw-b") < depth("main"));
    for (const n of nodes) assert.ok(n.x > 0 && n.x < canvasW && n.y > 0 && n.y < canvasH, n.id);
    for (const a of nodes) for (const b of nodes) {
      if (a !== b) assert.ok(Math.abs(a.x - b.x) >= 60 || Math.abs(a.y - b.y) >= 60, `${a.id} overlaps ${b.id}`);
    }
    const folded = draw(snap, orientation, { "switch:sw-b": true }).nodes.map((n) => n.id);
    assert.ok(folded.includes("switch:sw-b") && folded.includes("bedroom"));
    assert.ok(!folded.includes("main") && !folded.includes("ssid-router-wired"));
  }
});

test("without switches every access point still hangs off the gateway", async () => {
  const graph = await vite.ssrLoadModule("/src/features/topology/topologyGraph.ts");
  const snap = await homeWithSwitches(undefined);
  assert.deepEqual(snap.switches, []);
  const { nodes, edges } = graph.buildTopologyGraph({
    snap, groupBy: "type", ...graph.groupTopologyClients(snap.clients, "type"), onlineCount: 4, collapsed: {}, narrow: false, orientation: "horizontal",
  });
  for (const id of ["main", "bedroom", "living", "ssid-router-wired"]) assert.equal(edges.find((e) => e.to === id).from, "gateway");
  assert.equal(nodes.find((n) => n.id === "main").x, 555);
});

test("the phone tree nests the same switches and shows every access point once", async () => {
  const { MobileTopologyTree } = await vite.ssrLoadModule("/src/components/observe/MobileTopologyTree.tsx");
  const html = async (switches) => renderToStaticMarkup(createElement(MobileTopologyTree, {
    snap: await homeWithSwitches(switches), bandFilter: "all", query: "", onSelectClient: () => {},
  }));
  const nested = await html(SWITCHES);
  const order = ["Switch A", "Switch B", 'title="main"', 'title="bedroom"', 'title="living"'].map((s) => nested.indexOf(s));
  assert.ok(order[0] > 0);
  assert.deepEqual([...order].sort((a, b) => a - b), order);
  assert.equal(nested.match(/title="main"/g).length, 1);
  assert.ok(!nested.includes("台直连网关"));
  assert.ok((await html(undefined)).includes("台直连网关"));
});

test("duplicate and looping switches are drawn once instead of vanishing or recursing", async () => {
  const LOOP = [
    { id: "sw-a", name: "Switch A", uplinkNode: "sw-b", wiredClients: true },
    { id: "sw-b", name: "Switch B", uplinkNode: "sw-a", wiredClients: true },
    { id: "sw-a", name: "Copy of A", uplinkNode: "router" },
    { id: "sw-c", name: "Switch C", uplinkNode: "sw-c" },
    { id: "sw-d", name: "Switch D", uplinkNode: "missing" },
    { id: "router", name: "Not a switch", uplinkNode: "sw-a" },
    { id: " " }, null,
  ];
  const { switches } = await homeWithSwitches(LOOP);
  assert.deepEqual(switches.map((s) => [s.id, s.name, s.uplinkNodeId, s.wiredClients]), [
    ["sw-a", "Switch A", "sw-b", true], ["sw-b", "Switch B", "router", false],
    ["sw-c", "Switch C", "router", false], ["sw-d", "Switch D", "router", false],
  ]);

  // 不经过 normalizeSwitches 也要安全。
  const raw = LOOP.filter((s) => s?.name).map((s) => ({ ...s, uplinkNodeId: s.uplinkNode, wiredClients: s.wiredClients === true }));
  const aps = ["sw-a", "sw-b", "sw-c", "sw-d", "gone"].map((switchId, i) => ({ ap: { id: `ap-${i}`, switchId } }));
  const tree = types.groupBySwitch(raw, aps);
  const flat = (branches) => branches.flatMap((b) => [b, ...flat(b.children)]);
  const drawn = flat(tree.switchBranches);
  assert.deepEqual(drawn.map((b) => b.sw.id).sort(), ["sw-a", "sw-b", "sw-c", "sw-d"]);
  assert.equal(drawn.find((b) => b.sw.id === "sw-a").sw.name, "Switch A");
  assert.equal(drawn.filter((b) => b.hostsWired).length, 1);
  assert.deepEqual([...drawn.flatMap((b) => b.apBranches), ...tree.rootAps].map((b) => b.ap.id).sort(), aps.map((b) => b.ap.id));
});

test("live telemetry drops switch entries without an id", async () => {
  const { fetchLiveTelemetry } = await vite.ssrLoadModule("/src/engine/api/telemetryApi.ts");
  const realFetch = globalThis.fetch;
  const load = async (switches) => {
    globalThis.fetch = async () => Response.json({ timestamp: 1000, system: {}, switches });
    return (await fetchLiveTelemetry()).switches;
  };
  try {
    assert.deepEqual(await load([{ id: "sw-a" }, { id: " " }, { name: "x" }, null, "sw-b"]), [{ id: "sw-a" }]);
    assert.deepEqual(await load({ id: "sw-a" }), []);
    assert.equal(await load(undefined), undefined);
  } finally {
    globalThis.fetch = realFetch;
  }
});

test("a phone switch with nothing visible below it leaves no gap or trunk line", async () => {
  const { MobileTopologyTree } = await vite.ssrLoadModule("/src/components/observe/MobileTopologyTree.tsx");
  const snap = await homeWithSwitches([...SWITCHES, { id: "sw-c", name: "Switch C", uplinkNode: "sw-a" }]);
  const lists = (apNodes, bandFilter) => renderToStaticMarkup(createElement(MobileTopologyTree, {
    snap: { ...snap, apNodes }, bandFilter, query: "", onSelectClient: () => {},
  })).match(/relative mt-3 flex flex-col gap-3 pl-5/g).length;
  // 主干、Switch A、Switch B 各一个；Switch C 下面没有东西。
  assert.equal(lists(snap.apNodes, "all"), 3);
  // Switch B 只带有线设备，筛 5G 后也没有子节点。
  const noApOnB = snap.apNodes.filter((ap) => ap.switchId !== "sw-b");
  assert.equal(lists(noApOnB, "all"), 3);
  assert.equal(lists(noApOnB, "5g"), 2);
});
