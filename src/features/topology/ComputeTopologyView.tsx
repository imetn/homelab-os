import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { NetworkSnapshot } from "../../types/network";
import { HardwareGlyph } from "../../components/HardwareGlyph";
import { ContainerLogo } from "../../components/ContainerLogo";
import { IconSearch as Search } from "../../components/v5/KubaiIcons";

function fmtUptime(sec?: number): string {
  if (!sec || sec <= 0) return "—";
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  if (d > 0) return `${d}d ${h}h`;
  const m = Math.floor((sec % 3600) / 60);
  return h > 0 ? `${h}h ${m}m` : `${m}m`;
}

export function ComputeTopologyView({ snap }: { snap: NetworkSnapshot }) {
  const [dockerQuery, setDockerQuery] = useState("");
  const pve = snap.pve;
  const runningGuests = useMemo(() => (pve?.guests ?? []).filter((g) => g.status === "running"), [pve]);
  const stoppedGuests = useMemo(() => (pve?.guests ?? []).filter((g) => g.status !== "running"), [pve]);

  const clientIpByName = useMemo(() => {
    const map = new Map<string, string>();
    for (const c of snap.clients) {
      if (!c.ip) continue;
      if (c.hostname) map.set(c.hostname.toLowerCase(), c.ip);
      if (c.name) map.set(c.name.toLowerCase(), c.ip);
    }
    return map;
  }, [snap.clients]);

  const resolveGuestIp = (name: string, directIp?: string): string | undefined => {
    if (directIp) return directIp;
    const low = name.toLowerCase();
    if (low.includes("openwrt")) return snap.router.gatewayIp;
    if (clientIpByName.has(low)) return clientIpByName.get(low);
    for (const [k, ip] of clientIpByName.entries()) {
      if (k.startsWith(low.slice(0, 6)) || low.startsWith(k.slice(0, 6))) return ip;
    }
    return undefined;
  };

  const filteredContainers = useMemo(() => {
    const q = dockerQuery.trim().toLowerCase();
    if (!q) return snap.docker;
    return snap.docker.filter(
      (c) => c.name.toLowerCase().includes(q) || c.image.toLowerCase().includes(q) || c.ports.toLowerCase().includes(q),
    );
  }, [snap.docker, dockerQuery]);

  const runningDockerCount = snap.docker.filter((c) => c.status === "running").length;
  const hsNodes = snap.tailscale.nodes ?? [];
  const hsOnlineCount = hsNodes.filter((n) => n.online).length;

  if (!pve) {
    return (
      <div className="mx-auto flex w-full max-w-[1200px] flex-col items-center justify-center gap-2 px-6 py-16 text-center text-[var(--u5-ink-3)]">
        <span className="text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">{tr("未配置 PVE 虚拟化宿主机")}</span>
        <span className="text-[length:var(--u5-fs-sm)]">{tr("配置 PVE_URL 与只读 PVE_TOKEN 后将自动呈现宿主机、VM/CT 与容器拓扑")}</span>
      </div>
    );
  }

  return (
    <div className="mx-auto flex w-full max-w-[1400px] flex-col gap-5 px-4 py-5 sm:px-6">
      {/* Level 1: Physical Hypervisor Node (PVE Host) */}
      <section className="u5-m-card flex flex-col gap-4 border border-[var(--u5-border)] bg-[var(--u5-surface)] p-4 sm:p-5">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <HardwareGlyph kind="server" size="sm" />
            <div className="flex flex-col">
              <div className="flex items-center gap-2">
                <h2 className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  Proxmox VE · {pve.node.toUpperCase()}
                </h2>
                <span
                  className={`u5-badge ${
                    pve.online
                      ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                      : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  }`}
                >
                  {pve.online ? tr("物理宿主机在线") : tr("离线")}
                </span>
              </div>
              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {pve.cpuCores} Threads · {tr("运行")} {fmtUptime(pve.uptimeSec)}
                {typeof pve.powerW === "number" ? ` · ${pve.powerW.toFixed(1)} W` : ""}
              </span>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-4 text-[length:var(--u5-fs-sm)]">
            <div className="flex flex-col items-end">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">CPU</span>
              <span className="u5-mono font-semibold text-[var(--u5-ink)]">{pve.cpuPct.toFixed(1)}%</span>
            </div>
            <div className="flex flex-col items-end">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("内存")}</span>
              <span className="u5-mono font-semibold text-[var(--u5-ink)]">
                {pve.memUsedGb.toFixed(1)} / {pve.memTotalGb.toFixed(0)} GB
              </span>
            </div>
            <div className="flex flex-col items-end">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">VM / CT</span>
              <span className="u5-mono font-semibold text-[var(--u5-ok)]">
                {runningGuests.length} / {pve.guests.length}
              </span>
            </div>
            <div className="flex flex-col items-end">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">Docker</span>
              <span className="u5-mono font-semibold text-[var(--u5-blue)]">
                {runningDockerCount} / {snap.docker.length}
              </span>
            </div>
          </div>
        </div>
      </section>

      {/* Connector stem */}
      <div className="mx-auto -my-3 h-5 w-px bg-[var(--u5-border)]" aria-hidden="true" />

      {/* Level 2: Running VMs & LXC Containers */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {runningGuests.map((g) => {
          const low = g.name.toLowerCase();
          const isOpenWrt = low.includes("openwrt");
          const isDebian = low.includes("debian");
          const isHeadscale = low.includes("headscale");
          const isEmby = low.includes("emby");
          const ip = resolveGuestIp(g.name, g.ip);
          const spanFull = isDebian && snap.docker.length > 0;

          return (
            <section
              key={`${g.type}-${g.vmid}`}
              className={`u5-m-card flex flex-col gap-3.5 border border-[var(--u5-border)] bg-[var(--u5-surface)] p-4 ${
                spanFull ? "lg:col-span-2" : ""
              }`}
            >
              {/* Guest Header */}
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--u5-hairline)] pb-3">
                <div className="flex items-center gap-2.5">
                  <span className="h-2.5 w-2.5 shrink-0 rounded-full bg-[var(--u5-ok)]" />
                  <span className="u5-mono rounded bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink-2)]">
                    {g.type === "lxc" ? "CT" : "VM"} {g.vmid}
                  </span>
                  <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{g.name}</span>
                  {ip && (
                    <span className="u5-mono rounded-full bg-[var(--u5-blue)]/10 px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)]">
                      {ip}
                    </span>
                  )}
                </div>
                <div className="u5-mono flex items-center gap-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  <span>CPU {g.cpuPct.toFixed(1)}%</span>
                  <span>
                    {g.memUsedGb.toFixed(1)} / {g.memMaxGb.toFixed(1)} GB
                  </span>
                  <span className="text-[var(--u5-ink-3)]">{fmtUptime(g.uptimeSec)}</span>
                </div>
              </div>

              {/* Guest Body: OpenWrt Gateway */}
              {isOpenWrt && (
                <div className="grid grid-cols-1 gap-2 text-[length:var(--u5-fs-xs)] sm:grid-cols-2">
                  {(snap.router.wanLines ?? []).map((wl) => (
                    <div
                      key={wl.iface}
                      className="flex items-center justify-between rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2"
                    >
                      <span className="flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
                        <span className={`h-1.5 w-1.5 rounded-full ${wl.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]/40"}`} />
                        {wl.label} ({wl.device.toUpperCase()})
                      </span>
                      <span className="u5-mono text-[var(--u5-ink-2)]">{wl.ip || "—"}</span>
                    </div>
                  ))}
                  <div className="flex items-center justify-between rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2">
                    <span className="font-medium text-[var(--u5-ink)]">{tr("代理内核 (Nikki)")}</span>
                    <span className="u5-mono text-[var(--u5-blue)]">
                      {snap.mihomo.online ? tr("{0} 连接", snap.mihomo.activeConnections) : tr("离线")}
                    </span>
                  </div>
                </div>
              )}

              {/* Guest Body: Debian Docker Containers */}
              {isDebian && snap.docker.length > 0 && (
                <div className="flex flex-col gap-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
                      {tr("Docker 容器分布 ({0} / {1} 运行中)", runningDockerCount, snap.docker.length)}
                    </span>
                    <div className="u5-search w-full sm:w-56">
                      <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
                      <input
                        value={dockerQuery}
                        onChange={(e) => setDockerQuery(e.target.value)}
                        placeholder={tr("筛选容器名或端口…")}
                        aria-label={tr("筛选容器")}
                      />
                    </div>
                  </div>
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-4">
                    {filteredContainers.map((c) => {
                      const up = c.status === "running";
                      return (
                        <div
                          key={c.id}
                          className="flex flex-col gap-1.5 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2.5"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <div className="flex min-w-0 items-center gap-2">
                              <ContainerLogo name={c.name} image={c.image} size={18} />
                              <span className="truncate text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                                {c.name}
                              </span>
                            </div>
                            <span
                              className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                                up ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]/40"
                              }`}
                            />
                          </div>
                          <div className="u5-mono flex items-center justify-between gap-2 text-[11px] text-[var(--u5-ink-3)]">
                            <span className="truncate">{c.ports && c.ports !== "-" ? c.ports : c.image.split(":")[0]}</span>
                            <span className="shrink-0">
                              {typeof c.cpuPct === "number" ? `${c.cpuPct.toFixed(1)}%` : "—"} ·{" "}
                              {typeof c.memMb === "number" ? `${Math.round(c.memMb)}M` : "—"}
                            </span>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}

              {/* Guest Body: Headscale Nodes */}
              {isHeadscale && hsNodes.length > 0 && (
                <div className="flex flex-col gap-2">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
                    {tr("Headscale 组网节点 ({0} / {1} 在线)", hsOnlineCount, hsNodes.length)}
                  </span>
                  <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                    {hsNodes.map((n) => (
                      <div
                        key={n.id}
                        className="flex items-center justify-between gap-2 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)]"
                      >
                        <span className="flex min-w-0 items-center gap-1.5 truncate text-[var(--u5-ink)]">
                          <span
                            className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                              n.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]/40"
                            }`}
                          />
                          <span className="truncate">{n.name}</span>
                        </span>
                        <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">{n.ip}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {/* Guest Body: Emby or generic LXC/VM */}
              {isEmby && (
                <div className="flex items-center justify-between rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2 text-[length:var(--u5-fs-xs)]">
                  <span className="font-medium text-[var(--u5-ink)]">{tr("影音媒体服务器 (硬件解码)")}</span>
                  <span className="u5-mono text-[var(--u5-blue)]">{ip ? `${ip}:8096` : "—"}</span>
                </div>
              )}
            </section>
          );
        })}
      </div>

      {/* Stopped Guests Footer */}
      {stoppedGuests.length > 0 && (
        <section className="flex flex-wrap items-center gap-2 rounded-xl border border-dashed border-[var(--u5-border)] px-4 py-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span className="font-medium">{tr("已关机虚拟机 / 容器")}：</span>
          {stoppedGuests.map((g) => (
            <span
              key={`${g.type}-${g.vmid}`}
              className="u5-mono inline-flex items-center gap-1.5 rounded-md bg-[var(--u5-subtle)] px-2 py-0.5 text-[var(--u5-ink-2)]"
            >
              <span className="h-1.5 w-1.5 rounded-full bg-[var(--u5-ink-3)]/40" />
              {g.type === "lxc" ? "CT" : "VM"} {g.vmid} · {g.name} ({g.memMaxGb.toFixed(0)}G)
            </span>
          ))}
        </section>
      )}
    </div>
  );
}
