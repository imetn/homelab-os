import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { maskPublicIp, useMaskWanIp } from "../../lib/privacy";
import {
  IconCloud as Cloud,
  IconCode as Code2,
  IconGamepad as Gamepad2,
  IconGlobe as Globe,
  IconHome as Home,
  IconMessages as MessagesSquare,
  IconPlay as Play,
  IconServer as Server,
} from "../../components/v5/KubaiIcons";
import type { NetworkSnapshot, SnapshotFreshness } from "../../types/network";
import type { PingProbeItem } from "../../engine/policy6Api";
import { IspCarrierLogo } from "../../components/IspCarrierLogo";
import { N150Chassis } from "../../components/N150Chassis";
import { CapsuleSeg, DualAreaChart, VendorLatencyGrid, fmtGb, fmtMbps, fmtUptimeZh } from "../../components/v5/UniFiPrimitives";

export interface OverviewChartSeries {
  down: number[];
  up: number[];
  labels: string[];
  span: string;
}

export interface LiveAppItem {
  id: string;
  label: string;
  color: string;
  conns: number;
}

export function FreshnessBadge({ freshness }: { freshness: SnapshotFreshness }) {
  if (freshness !== "paused" && freshness !== "stale") return null;
  const isStale = freshness === "stale";
  return (
    <span
      role="status"
      aria-live="polite"
      className={`u5-badge ${
        isStale
          ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
      }`}
    >
      <span
        className={`h-1.5 w-1.5 rounded-full ${
          isStale ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ink-3)]"
        }`}
      />
      <span>{isStale ? tr("数据已过期") : tr("已暂停")}</span>
    </span>
  );
}

export function SmartCategoryIcon({ id, label }: { id: string; label: string }) {
  const hay = `${id} ${label}`.toLowerCase();
  const cls = "shrink-0 text-[var(--u5-ink-2)]";
  if (hay.includes("ai") || hay.includes("llm") || hay.includes("gpt") || hay.includes("claude")) {
    return <MessagesSquare size={13} className={cls} />;
  }
  if (hay.includes("云") || hay.includes("办公") || hay.includes("cloud") || hay.includes("apple") || hay.includes("microsoft")) {
    return <Cloud size={13} className={cls} />;
  }
  if (hay.includes("家居") || hay.includes("iot") || hay.includes("home") || hay.includes("米家")) {
    return <Home size={13} className={cls} />;
  }
  if (hay.includes("自建") || hay.includes("内网") || hay.includes("nas") || hay.includes("server") || hay.includes("lan")) {
    return <Server size={13} className={cls} />;
  }
  if (hay.includes("视频") || hay.includes("流媒体") || hay.includes("media") || hay.includes("video") || hay.includes("youtube")) {
    return <Play size={13} className={cls} />;
  }
  if (hay.includes("游戏") || hay.includes("game") || hay.includes("steam")) {
    return <Gamepad2 size={13} className={cls} />;
  }
  if (hay.includes("开发") || hay.includes("代码") || hay.includes("github") || hay.includes("dev")) {
    return <Code2 size={13} className={cls} />;
  }
  return <Globe size={13} className={cls} />;
}

export function IspHealthBar({
  timeline,
  emptyTone = "subtle",
}: {
  timeline: NetworkSnapshot["ispTimeline"];
  emptyTone?: "subtle" | "ok";
}) {
  if (timeline.length === 0) {
    return (
      <div
        className={`h-[6px] w-full rounded-full ${
          emptyTone === "ok" ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-subtle)]"
        }`}
      />
    );
  }
  return (
    <div className="flex h-[6px] gap-[1.5px] overflow-hidden rounded-full">
      {timeline.map((slot, idx) => {
        const color =
          slot.status === "outage"
            ? "var(--u5-bad)"
            : slot.status === "degraded"
              ? "var(--u5-warn)"
              : slot.status === "minor"
                ? "var(--u5-ok-soft)"
                : slot.status === "unknown"
                  ? "var(--u5-border)"
                  : "var(--u5-ok)";
        const tip =
          slot.status === "unknown"
            ? tr("{0} 无采样", slot.hourLabel)
            : slot.status === "outage"
              ? slot.offlineSamples != null && slot.samples != null
                ? tr("{0} 线路故障 (离线 {1}/{2})", slot.hourLabel, slot.offlineSamples, slot.samples)
                : tr("{0} 线路故障", slot.hourLabel)
              : slot.status === "degraded"
                ? slot.offlineSamples
                  ? tr("{0} 线路波动 (离线 {1}/{2})", slot.hourLabel, slot.offlineSamples, slot.samples ?? "—")
                  : tr("{0} 延迟偏高 (峰值 {1}ms)", slot.hourLabel, slot.latencyMs)
                : slot.status === "minor"
                  ? tr("{0} 瞬断 {1} 次 (峰值 {2}ms)", slot.hourLabel, slot.offlineSamples ?? 1, slot.latencyMs)
                  : tr("{0} 正常 (峰值 {1}ms)", slot.hourLabel, slot.latencyMs);
        return <div key={idx} className="flex-1" title={tip} style={{ background: color }} />;
      })}
    </div>
  );
}

function formatPeakMbps(val: number): string {
  if (!Number.isFinite(val) || val < 0) return "—";
  if (val === 0) return "0 Mbps";
  if (val >= 1000) return `${(val / 1000).toFixed(2)} Gbps`;
  if (val >= 100) return `${val.toFixed(0)} Mbps`;
  if (val >= 1) return `${val.toFixed(1)} Mbps`;
  return `${Math.round(val * 1000)} Kbps`;
}

export function OverviewThroughputPanel({
  snap,
  chartSeries,
  total24hGb,
}: {
  snap: NetworkSnapshot;
  chartSeries: OverviewChartSeries;
  total24hGb: number;
}) {
  const [selectedWan, setSelectedWan] = useState<string>("all");
  const wanLines = snap.router.wanLines ?? [];
  const activeLine = selectedWan !== "all" ? wanLines.find((w) => w.iface === selectedWan) : undefined;

  const activeSeries = useMemo<OverviewChartSeries>(() => {
    if (!activeLine) return chartSeries;
    const raw = (snap.wanLineRates?.[activeLine.iface] ?? []).slice(-360);
    if (raw.length < 2) {
      return { down: [activeLine.rxMbps], up: [activeLine.txMbps], labels: [tr("现在")], span: "" };
    }
    const fmtTime = (ms?: number) => {
      if (!ms) return "-";
      const d = new Date(ms);
      return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
    };
    const down = raw.map((r) => (r.down * 8) / 1e6);
    const up = raw.map((r) => (r.up * 8) / 1e6);
    const labels =
      raw.length >= 5
        ? [
            fmtTime(raw[0]?.at),
            fmtTime(raw[Math.floor(raw.length * 0.25)]?.at),
            fmtTime(raw[Math.floor(raw.length * 0.5)]?.at),
            fmtTime(raw[Math.floor(raw.length * 0.75)]?.at),
            tr("现在"),
          ]
        : [fmtTime(raw[0]?.at), tr("现在")];
    return { down, up, labels, span: chartSeries.span };
  }, [activeLine, chartSeries, snap.wanLineRates]);

  const liveUpMbps = activeLine ? activeLine.txMbps : snap.router.wan1UpMbps;
  const liveDownMbps = activeLine ? activeLine.rxMbps : snap.router.wan1DownMbps;

  let maxUp = -1;
  for (const v of activeSeries.up) {
    if (Number.isFinite(v) && v >= 0 && v > maxUp) maxUp = v;
  }
  let maxDown = -1;
  for (const v of activeSeries.down) {
    if (Number.isFinite(v) && v >= 0 && v > maxDown) maxDown = v;
  }
  const hasPeak = maxUp >= 0 || maxDown >= 0;

  return (
    <section className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("互联网实时吞吐")}</span>
          <FreshnessBadge freshness={snap.freshness} />
          {wanLines.length > 1 && (
            <div className="inline-flex items-center gap-1 rounded-full bg-[var(--u5-subtle)] p-0.5 text-[length:var(--u5-fs-xs)]">
              <button
                type="button"
                onClick={() => setSelectedWan("all")}
                className={`rounded-full px-2 py-0.5 font-medium transition ${
                  selectedWan === "all"
                    ? "bg-[var(--u5-surface)] text-[var(--u5-ink)] shadow-xs"
                    : "text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {tr("全部 WAN")}
              </button>
              {wanLines.map((wl) => (
                <button
                  key={wl.iface}
                  type="button"
                  onClick={() => setSelectedWan(wl.iface)}
                  className={`u5-mono rounded-full px-2 py-0.5 font-medium transition ${
                    selectedWan === wl.iface
                      ? "bg-[var(--u5-surface)] text-[var(--u5-blue)] shadow-xs"
                      : "text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                  }`}
                >
                  {wl.label}
                </button>
              ))}
            </div>
          )}
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {tr("24 小时总计")}{" "}<strong className="font-medium text-[var(--u5-ink)]">{fmtGb(total24hGb)}</strong>
          </span>
          <span className="u5-mono inline-flex items-center gap-3 text-[length:var(--u5-fs-sm)] font-medium">
            <span className="text-[var(--rate-up)]">↑ {fmtMbps(liveUpMbps)}</span>
            <span className="text-[var(--rate-down)]">↓ {fmtMbps(liveDownMbps)}</span>
          </span>
        </div>
        <div className="u5-mono flex flex-wrap items-center gap-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {hasPeak && (
            <span className="whitespace-nowrap">
              {tr("峰值 ↑ {0} / ↓ {1}", formatPeakMbps(maxUp), formatPeakMbps(maxDown))}
            </span>
          )}
          {activeSeries.span && <span className="whitespace-nowrap">{activeSeries.span}</span>}
        </div>
      </div>
      <div className="[&_.u5-mono>span:last-child>span:not(:last-child)]:!hidden">
        <DualAreaChart
          downSeries={activeSeries.down}
          upSeries={activeSeries.up}
          xLabels={activeSeries.labels}
          height={244}
        />
      </div>
    </section>
  );
}

export interface OverviewWanSidebarProps {
  snap: NetworkSnapshot;
  sidebarTab: "wan1" | "tailscale";
  onSidebarTabChange: (tab: "wan1" | "tailscale") => void;
  pings: PingProbeItem[] | null;
  upPorts: number;
  onlineCount: number;
  runningDocker: number;
  total24hGb: number;
  proxySharePct: number;
  usLatency: number | undefined;
  liveApps: LiveAppItem[];
  nvmeDrive: NetworkSnapshot["storage"][number] | undefined;
  sataDrive: NetworkSnapshot["storage"][number] | undefined;
  onOpenHardware: () => void;
  onOpenRadio: () => void;
  onOpenClients: () => void;
  onOpenDocker: () => void;
  onOpenProxy: () => void;
  onOpenSpeed: () => void;
  onOpenDrive: () => void;
  onOpenEvents: () => void;
}

export function OverviewWanSection({
  snap,
  sidebarTab,
  onSidebarTabChange,
  pings,
  upPorts,
  onlineCount,
  runningDocker,
  total24hGb,
  proxySharePct,
  usLatency,
  liveApps,
  nvmeDrive,
  sataDrive,
  onOpenHardware,
  onOpenRadio,
  onOpenClients,
  onOpenDocker,
  onOpenProxy,
  onOpenSpeed,
  onOpenDrive,
  onOpenEvents,
}: OverviewWanSidebarProps) {
  const [maskWanIp] = useMaskWanIp();
  const routingItems =
    liveApps.length > 0
      ? liveApps.slice(0, 6)
      : snap.appTraffic.slice(0, 6).map((a) => ({
          id: a.id,
          label: a.name,
          color: "var(--u5-blue)",
          conns: a.connections,
        }));

  return (
    <aside className="u5-sticky-rail u5-pane-scroll flex min-h-0 flex-col justify-start gap-4 border-r border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-5 py-4">
      <section className="flex flex-col gap-2.5">
        <button
          type="button"
          onClick={onOpenHardware}
          className="group flex flex-col items-center gap-1 pt-0.5 text-center"
          title={tr("查看硬件与物理网口")}
        >
          <div className="flex h-[122px] w-full items-center justify-center">
            <N150Chassis size={212} leads ports={snap.ports} />
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("运行 {0}", fmtUptimeZh(snap.router.uptimeSec))}
          </span>
        </button>

        <div className="u5-mono grid grid-cols-4 gap-1 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-2 py-1.5 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <button type="button" onClick={onOpenHardware} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{upPorts}/{snap.ports.length}</span>{" "}{tr("口")}
          </button>
          <button type="button" onClick={onOpenRadio} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{snap.apNodes.length}</span> AP
          </button>
          <button type="button" onClick={onOpenClients} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{onlineCount}</span>{" "}{tr("终端")}
          </button>
          <button type="button" onClick={onOpenDocker} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{runningDocker}</span>{" "}{tr("容器##个数")}
          </button>
        </div>

        <CapsuleSeg
          className="w-full [&>button]:flex-1"
          value={sidebarTab}
          onChange={onSidebarTabChange}
          options={[
            { id: "wan1", label: snap.router.wanLines && snap.router.wanLines.length > 1 ? tr("多线 WAN") : "WAN" },
            { id: "tailscale", label: snap.tailscale.provider === "headscale" ? "Headscale" : "Tailscale" },
          ]}
        />

        {sidebarTab === "wan1" ? (
          <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
            {snap.router.wanLines && snap.router.wanLines.length > 0 ? (
              snap.router.wanLines.map((wl) => (
                <div key={wl.iface} className="flex items-center justify-between gap-2 py-[3px]">
                  <span className="flex shrink-0 items-center gap-1.5 whitespace-nowrap text-[var(--u5-ink-2)]">
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${wl.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]/40"}`}
                    />
                    {wl.label}
                    <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {wl.device.toUpperCase()}
                    </span>
                  </span>
                  <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                    {wl.ip ? maskPublicIp(wl.ip, maskWanIp) : tr("未拨号")}
                  </span>
                </div>
              ))
            ) : (
              <div className="flex items-center justify-between gap-3 py-[3px]">
                <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">WAN IPv4</span>
                <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">{snap.router.wanIp ? maskPublicIp(snap.router.wanIp, maskWanIp) : "-"}</span>
              </div>
            )}
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("LAN 网关")}</span>
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {snap.router.gatewayIp || "-"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("CPU / 内存")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {typeof snap.router.cpuLoadPct === "number" ? `${snap.router.cpuLoadPct.toFixed(1)}%` : "—"}{" "}
                {typeof snap.router.memUsedGb === "number" && typeof snap.router.memTotalGb === "number"
                  ? `${snap.router.memUsedGb.toFixed(1)} / ${snap.router.memTotalGb.toFixed(1)} GB`
                  : "—"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("温度 / 功耗")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {typeof snap.router.tempC === "number" && snap.router.tempC > 0 ? `${Math.round(snap.router.tempC)}°C` : "—"}{" "}
                {typeof snap.router.cpuPowerW === "number" ? `${snap.router.cpuPowerW.toFixed(1)} W` : ""}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("代理内核")}</span>
              <button type="button" onClick={onOpenProxy} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-blue)] hover:underline">
                {tr("{0} {1} 连接", snap.mihomo.mode === "rule" ? tr("智能分流") : snap.mihomo.mode === "global" ? tr("全局代理") : tr("全部直连"), snap.mihomo.activeConnections)}
              </button>
            </div>
          </div>
        ) : (
          <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("运行状态")}</span>
              <span className={`whitespace-nowrap font-medium ${snap.tailscale.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                {snap.tailscale.online
                  ? snap.tailscale.provider === "headscale"
                    ? tr("Headscale 在线")
                    : tr("子网网关在线")
                  : tr("未启动")}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                {snap.tailscale.provider === "headscale" ? tr("组网网段") : tr("宣告子网")}
              </span>
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {snap.tailscale.subnet || "—"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                {snap.tailscale.provider === "headscale" ? tr("在线 / 离线") : tr("直连 / 中继")}
              </span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {snap.tailscale.provider === "headscale"
                  ? tr("{0} 在线 / {1} 离线", snap.tailscale.directPeers ?? 0, snap.tailscale.relayPeers ?? 0)
                  : tr("{0} 直连 / {1} 中继", snap.tailscale.directPeers ?? 0, snap.tailscale.relayPeers ?? 0)}
              </span>
            </div>
            {snap.tailscale.nodes && snap.tailscale.nodes.length > 0 && (
              <div className="mt-1.5 flex flex-col gap-1 border-t border-[var(--u5-hairline)] pt-1.5">
                {snap.tailscale.nodes.map((n) => (
                  <div key={n.id} className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                    <span className="flex min-w-0 items-center gap-1.5 truncate text-[var(--u5-ink)]">
                      <span
                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                          n.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]/40"
                        }`}
                      />
                      <span className="truncate">{n.name}</span>
                    </span>
                    <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">{n.ip}</span>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </section>

      {snap.pve && (
        <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              PVE · {snap.pve.node.toUpperCase()}
            </span>
            <span
              className={`u5-mono text-[length:var(--u5-fs-xs)] font-medium ${
                snap.pve.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"
              }`}
            >
              {snap.pve.online
                ? `${snap.pve.cpuPct.toFixed(1)}% · ${snap.pve.memUsedGb.toFixed(1)}/${snap.pve.memTotalGb.toFixed(0)}G${
                    typeof snap.pve.powerW === "number" ? ` · ${snap.pve.powerW.toFixed(1)}W` : ""
                  }`
                : tr("离线")}
            </span>
          </div>
          {snap.pve.guests.length > 0 && (
            <div className="flex flex-col gap-1">
              {snap.pve.guests.map((g) => {
                const running = g.status === "running";
                return (
                  <div
                    key={`${g.type}-${g.vmid}`}
                    className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]"
                  >
                    <span className="flex min-w-0 items-center gap-1.5 truncate">
                      <span
                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                          running ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]/40"
                        }`}
                      />
                      <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                        {g.type === "lxc" ? "CT" : "VM"} {g.vmid}
                      </span>
                      <span className={`truncate ${running ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"}`}>
                        {g.name}
                      </span>
                    </span>
                    <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                      {running ? `${g.memUsedGb.toFixed(1)}G` : tr("已关机")}
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </section>
      )}

      <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <div className="flex min-w-0 items-center gap-1.5">
            <IspCarrierLogo carrierId={snap.router.ispCarrierId} size={17} />
            <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {snap.router.wanLines && snap.router.wanLines.length > 1
                ? tr("多线宽带 ({0} 线在线)", snap.router.wanLines.filter((w) => w.online).length)
                : snap.router.ispDisplay || snap.router.ispName || tr("宽带接入")}
            </span>
          </div>
          <button type="button" onClick={onOpenSpeed} className="shrink-0 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline">
            {tr("测速")}
          </button>
        </div>

        {snap.router.wanLines && snap.router.wanLines.length > 1 && (
          <div className="flex flex-col gap-1 py-0.5 text-[length:var(--u5-fs-xs)]">
            {snap.router.wanLines.map((wl) => {
              const shortIsp =
                wl.carrierId === "telecom"
                  ? tr("电信")
                  : wl.carrierId === "unicom"
                    ? tr("联通")
                    : wl.carrierId === "mobile"
                      ? tr("移动")
                      : wl.isp || "WAN";
              return (
                <div key={wl.iface} className="flex items-center justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-1.5 truncate text-[var(--u5-ink-2)]">
                    <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${wl.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]/40"}`} />
                    <span className="u5-mono font-medium text-[var(--u5-ink)]">{wl.label}</span>
                    <span className="truncate text-[var(--u5-ink-3)]">{shortIsp}</span>
                  </span>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                    ↑{fmtMbps(wl.txMbps)} ↓{fmtMbps(wl.rxMbps)}
                  </span>
                </div>
              );
            })}
          </div>
        )}

        <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("24 小时流量")}</span>
            <span className="u5-mono font-medium text-[var(--u5-ink)]">
              {fmtGb(total24hGb)} <span className="text-[var(--u5-ink-3)]">{tr("({0}% 代理)", proxySharePct)}</span>
            </span>
          </div>
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("实时速率")}</span>
            <span className="u5-mono inline-flex items-center gap-2 font-medium">
              <span className="text-[var(--rate-up)]">↑ {fmtMbps(snap.router.wan1UpMbps)}</span>{" "}
              <span className="text-[var(--rate-down)]">↓ {fmtMbps(snap.router.wan1DownMbps)}</span>
            </span>
          </div>
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("近期峰值")}</span>
            <span className="u5-mono inline-flex items-center gap-2 text-[var(--u5-ink-2)]">
              <span className="text-[var(--rate-up)]">
                ↑ {snap.router.ispPeakUpMbps && snap.router.ispPeakUpMbps > 0 ? fmtMbps(snap.router.ispPeakUpMbps) : "-"}
              </span>
              <span className="text-[var(--rate-down)]">
                ↓ {snap.router.ispPeakMbps > 0 ? fmtMbps(snap.router.ispPeakMbps) : "-"}
              </span>
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-1.5 pt-0.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="text-[var(--u5-ink-2)]">
              {tr("24h 线路健康")}{" "}
              <span className="u5-mono font-semibold text-[var(--u5-ok)]">
                {snap.wanUptime !== null ? `${snap.wanUptime.toFixed(2)}%` : snap.wanOnline ? "100%" : tr("离线")}
              </span>
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("重拨 {0}", typeof snap.router.wanAddress?.redials === "number" ? tr("{0} 次", snap.router.wanAddress.redials) : "—")}
            </span>
          </div>
          <IspHealthBar timeline={snap.ispTimeline} />
        </div>

        <VendorLatencyGrid
          pings={pings}
          fallbackDirectMs={snap.router.wan1LatencyMs}
          fallbackProxyMs={usLatency}
        />
      </section>

      <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("智能分流托管")}</span>
          <button type="button" onClick={onOpenProxy} className="text-[length:var(--u5-fs-sm)] text-[var(--u5-blue)] hover:underline">
            {snap.mihomo.online ? tr("托管中") : tr("离线")}
          </button>
        </div>
        <div className="grid grid-cols-2 gap-x-2 gap-y-0.5">
          {routingItems.map((app) => (
            <button
              key={app.id}
              type="button"
              onClick={onOpenProxy}
              className="-mx-1.5 flex h-7 min-w-0 items-center gap-1.5 rounded-[var(--u5-r-xs)] px-1.5 text-left text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)] transition hover:bg-[var(--u5-hover)]"
            >
              <SmartCategoryIcon id={app.id} label={app.label} />
              <span className="truncate">{app.label}</span>
            </button>
          ))}
        </div>
      </section>

      <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("服务与存储")}</span>
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ok)]">
            {snap.tailscale.online ? tr("已接管") : tr("待机")}
          </span>
        </div>
        <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
              {snap.tailscale.provider === "headscale" ? "Headscale" : "Tailscale"}
            </span>
            <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
              {snap.tailscale.online ? snap.tailscale.subnet || tr("在线") : tr("未连接")}
            </span>
          </div>
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("容器服务")}</span>
            <button type="button" onClick={onOpenDocker} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ok)] hover:underline">
              {tr("{0} / {1} 运行中", runningDocker, snap.docker.length)}
            </button>
          </div>
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("本地存储")}</span>
            <button type="button" onClick={onOpenDrive} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)] hover:text-[var(--u5-blue)]">
              {nvmeDrive ? `NVMe ${typeof nvmeDrive.tempC === "number" && nvmeDrive.tempC > 0 ? `${Math.round(nvmeDrive.tempC)}°C` : "—"}` : "-"}
              {sataDrive ? `  SATA ${sataDrive.state === "standby" ? tr("休眠") : typeof sataDrive.tempC === "number" && sataDrive.tempC > 0 ? `${Math.round(sataDrive.tempC)}°C` : "—"}` : ""}
            </button>
          </div>
        </div>
      </section>

      <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("近期动态与告警")}</span>
          <button type="button" onClick={onOpenEvents} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
            {tr("全部日志")}
          </button>
        </div>
        <div className="flex flex-col gap-1.5 text-[length:var(--u5-fs-sm)]">
          {(snap.systemEvents ?? []).slice(0, 3).length > 0 ? (
            (snap.systemEvents ?? []).slice(0, 3).map((ev, idx) => (
              <div key={ev.id || idx} className="flex items-center justify-between gap-2">
                <span
                  className={`truncate ${
                    ev.severity === "warning" || ev.severity === "critical"
                      ? "text-[var(--u5-warn)]"
                      : "text-[var(--u5-ink-2)]"
                  }`}
                >
                  {ev.message}
                </span>
                <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{ev.time}</span>
              </div>
            ))
          ) : (
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("暂无未处理告警")}</div>
          )}
        </div>
      </section>
    </aside>
  );
}
