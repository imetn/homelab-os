import { tr } from "../../i18n/index.ts";
import { useMemo, useState } from "react";
import { IconChevronRight as ChevronRight, IconRefresh as RefreshCw, IconSearch as Search, IconX as X } from "../../components/v5/KubaiIcons";
import { DomainBrandIcon, resolveDomainBrand } from "../../components/v5/DomainBrandIcon";
import { CapsuleSeg } from "../../components/v5/UniFiPrimitives";
import type {
  LiveClientAuditDomain,
  LiveClientAuditResponse,
  LiveClientTimelineSlot,
} from "../../engine/liveAdapter";
import {
  TIMELINE_WINDOWS,
  fmtBytesCompact,
  type AggDomainRow,
  type AuditWindow,
  type TimelineSummary,
} from "./useClientLogs";
import { aggregateClientServices, type AggServiceRow } from "./serviceClassifier";
import { saveServiceOverride, type LiveServiceIdentity } from "../../engine/api/telemetryApi";

function getQuickCategories(): string[] {
  return [
    "AI / LLM",
    tr("视频与流媒体"),
    tr("开发与代码"),
    tr("云服务与办公"),
    tr("社交与通讯"),
    tr("购物与生活"),
    tr("出行与生活"),
    tr("代理与隧道"),
    tr("自建与内网"),
    tr("自定义归类"),
  ];
}

function suggestPattern(host: string): string {
  const h = host.trim().toLowerCase();
  if (/^\d{1,3}(\.\d{1,3}){3}(\/\d{1,2})?$/.test(h) || h.includes(":")) return h;
  const parts = h.split(".");
  if (parts.length >= 3) {
    const last2 = parts.slice(-2).join(".");
    if (/^(com|net|org|gov|edu)\.(cn|hk|tw|uk|jp)$/.test(last2) && parts.length >= 4) {
      return `.${parts.slice(-3).join(".")}`;
    }
    return `.${last2}`;
  }
  return h;
}

interface ClientTimelineSectionProps {
  isControlled: boolean;
  auditWindow: AuditWindow;
  onAuditWindowChange: (next: AuditWindow) => void;
  domainQuery: string;
  onDomainQueryChange: (next: string) => void;
  timelineView: "slots" | "domains" | "services";
  onTimelineViewChange: (next: "slots" | "domains" | "services") => void;
  audit: LiveClientAuditResponse | null;
  auditLoading: boolean;
  auditError: string | null;
  timelineSlots: LiveClientTimelineSlot[];
  aggregatedDomains: AggDomainRow[];
  timelineSummary: TimelineSummary;
  visibleLimit: number;
  onLoadMore: () => void;
}

export function ClientTimelineSection({
  isControlled,
  auditWindow,
  onAuditWindowChange,
  domainQuery,
  onDomainQueryChange,
  timelineView,
  onTimelineViewChange,
  audit,
  auditLoading,
  auditError,
  timelineSlots,
  aggregatedDomains,
  timelineSummary,
  visibleLimit,
  onLoadMore,
}: ClientTimelineSectionProps) {
  const [localOverrides, setLocalOverrides] = useState<Record<string, LiveServiceIdentity>>({});

  const mergedServiceMap = useMemo(() => {
    if (!audit?.services && Object.keys(localOverrides).length === 0) return undefined;
    return { ...(audit?.services ?? {}), ...localOverrides };
  }, [audit?.services, localOverrides]);

  const aggregatedServices = useMemo(
    () => aggregateClientServices(aggregatedDomains, mergedServiceMap),
    [aggregatedDomains, mergedServiceMap],
  );
  const maxServiceBytes = Math.max(1, aggregatedServices[0]?.totalBytes ?? 1);
  const maxDomainBytes = Math.max(1, aggregatedDomains[0]?.totalBytes ?? 1);
  const shownSlots = timelineSlots.slice(0, visibleLimit);
  const shownDomains = aggregatedDomains.slice(0, visibleLimit);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        {!isControlled && (
          <CapsuleSeg<AuditWindow>
            className="max-lg:!grid max-lg:w-full max-lg:grid-cols-6 max-lg:[&>button]:!px-1 lg:[&>button]:!px-3"
            value={auditWindow}
            onChange={onAuditWindowChange}
            options={TIMELINE_WINDOWS.map((w) => ({ id: w, label: w }))}
          />
        )}

        <div className={`flex min-w-0 items-center gap-2 ${isControlled ? "w-full justify-between" : ""}`}>
          <div className="u5-search min-w-0 flex-1 lg:w-[240px] lg:flex-initial">
            <Search size={15} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              type="text"
              value={domainQuery}
              onChange={(e) => onDomainQueryChange(e.target.value)}
              placeholder={tr("搜域名")}
              aria-label={tr("筛选访问域名")}
            />
            {domainQuery && (
              <button
                type="button"
                aria-label={tr("清空筛选")}
                onClick={() => onDomainQueryChange("")}
                className="shrink-0 text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
              >
                <X size={13} />
              </button>
            )}
          </div>

          <CapsuleSeg<"slots" | "domains" | "services">
            className="[&>button]:!px-3"
            value={timelineView}
            onChange={onTimelineViewChange}
            options={[
              { id: "services", label: tr("服务归类") },
              { id: "slots", label: tr("时间线") },
              { id: "domains", label: tr("域名排行") },
            ]}
          />
        </div>
      </div>

      <div className="u5-m-card grid grid-cols-2 gap-y-3 py-3 text-center sm:grid-cols-4 md:border md:border-[var(--u5-hairline)] md:shadow-none">
        <div className="px-1.5 [&_.u5-mono]:text-[length:var(--u5-fs-md)] [&_.u5-mono]:[text-wrap:balance]">
          <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("窗口下行")}</div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold text-[var(--rate-down)]">
            {audit ? fmtBytesCompact(timelineSummary.down) : "—"}
          </div>
        </div>
        <div className="px-1.5 [&_.u5-mono]:text-[length:var(--u5-fs-md)] [&_.u5-mono]:[text-wrap:balance]">
          <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("窗口上行")}</div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold text-[var(--rate-up)]">
            {audit ? fmtBytesCompact(timelineSummary.up) : "—"}
          </div>
        </div>
        <div className="px-1.5 [&_.u5-mono]:text-[length:var(--u5-fs-md)] [&_.u5-mono]:[text-wrap:balance]">
          <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("代理占比")}</div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {audit ? `${timelineSummary.proxyPct}%` : "—"}
          </div>
        </div>
        <div className="px-1.5 [&_.u5-mono]:text-[length:var(--u5-fs-md)] [&_.u5-mono]:[text-wrap:balance]">
          <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("命中域名 / 归档")}</div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {audit ? (
              <>
                <span className="whitespace-nowrap">{tr("{0} 个", timelineSummary.domainCount)}</span> /{" "}
                <span className="whitespace-nowrap">{tr("{0} 天", audit.retentionDays)}</span>
              </>
            ) : (
              "—"
            )}
          </div>
        </div>
      </div>

      {auditError ? (
        <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-bad)]/25 bg-[var(--u5-bad-soft)] px-4 py-8 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-bad)]">
          {auditError}
        </div>
      ) : auditLoading && !audit ? (
        <div className="flex items-center justify-center gap-2 py-16 text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
          <RefreshCw size={15} className="animate-spin text-[var(--u5-blue)]" />
          <span>{tr("正在读取 {0} 访问归档…", auditWindow)}</span>
        </div>
      ) : timelineView === "slots" ? (
        timelineSlots.length === 0 ? (
          <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] bg-[var(--u5-surface)] py-12 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
            {domainQuery.trim() ? tr("近 {0} 无「{1}」记录", auditWindow, domainQuery.trim()) : tr("近 {0} 无访问记录", auditWindow)}
          </div>
        ) : (
          <div className="flex flex-col gap-3">
            <div className="u5-m-card divide-y divide-[var(--u5-hairline)] overflow-hidden md:border md:border-[var(--u5-hairline)] md:shadow-none">
              {shownSlots.map((slot) => {
                return (
                  <div
                    key={`${slot.ts}-${slot.label}`}
                    className="flex flex-col gap-2 px-4 py-3"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
                      <div className="flex items-center gap-2">
                        <span className="u5-mono font-semibold text-[var(--u5-ink)]">
                          {slot.label}
                        </span>
                        <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                          {slot.granularity === "minute" ? tr("分钟片") : tr("小时片")}
                        </span>
                        {slot.conns > 0 && (
                          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("{0} 连接", slot.conns)}</span>
                        )}
                      </div>
                      <div className="u5-mono flex items-center gap-3 text-[length:var(--u5-fs-sm)]">
                        <span className="text-[var(--rate-up)]">↑ {fmtBytesCompact(slot.upBytes)}</span>
                        <span className="text-[var(--rate-down)]">↓ {fmtBytesCompact(slot.downBytes)}</span>
                      </div>
                    </div>
                    {slot.domains && slot.domains.length > 0 && (
                      <div className="flex flex-wrap gap-1.5">
                        {slot.domains.map((dom: LiveClientAuditDomain, domIdx: number) => {
                          const brand = resolveDomainBrand(dom.h);
                          return (
                            <button
                              key={`${slot.ts}-${dom.h}-${domIdx}`}
                              type="button"
                              onClick={() => onDomainQueryChange(dom.h)}
                              title={`${brand ? `${brand.name} / ` : ""}${dom.h} (↑ ${fmtBytesCompact(dom.u)} / ↓ ${fmtBytesCompact(dom.d)} / ${dom.e || (dom.p ? tr("代理") : tr("直连"))})`}
                              className="inline-flex max-w-full items-center gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-subtle)]/55 px-2.5 py-1 text-[length:var(--u5-fs-sm)] transition hover:border-[var(--u5-blue)]/50 hover:bg-[var(--u5-selected)]/40"
                            >
                              <DomainBrandIcon host={dom.h} isProxy={dom.p} size={14} />
                              <span className="u5-mono max-w-[260px] truncate text-[var(--u5-ink)]">{dom.h}</span>
                              <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                {fmtBytesCompact((dom.d || 0) + (dom.u || 0))}
                              </span>
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
            {timelineSlots.length > visibleLimit && (
              <button type="button" onClick={onLoadMore} className="u5-btn u5-btn-secondary mx-auto">
                {tr("展开更多 ({0})", timelineSlots.length - visibleLimit)}
              </button>
            )}
          </div>
        )
      ) : timelineView === "services" ? (
        <ClientServicesList
          aggregatedServices={aggregatedServices}
          aggregatedDomains={aggregatedDomains}
          maxServiceBytes={maxServiceBytes}
          onDomainQueryChange={onDomainQueryChange}
          onTimelineViewChange={onTimelineViewChange}
          onApplyOverride={(updates) => setLocalOverrides((prev) => ({ ...prev, ...updates }))}
        />
      ) : aggregatedDomains.length === 0 ? (
        <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] bg-[var(--u5-surface)] py-12 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
          {tr("暂无域名统计记录")}
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          <div className="divide-y divide-[var(--u5-hairline)] overflow-hidden rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] bg-[var(--u5-surface)]">
            {shownDomains.map((dom) => {
              const pct = Math.max(2, Math.round((dom.totalBytes / maxDomainBytes) * 100));
              const brand = resolveDomainBrand(dom.host);
              return (
                <div
                  key={dom.host}
                  className="flex items-center justify-between gap-3 px-4 py-2.5 text-[length:var(--u5-fs-sm)] transition hover:bg-[var(--u5-hover)]/50"
                >
                  <div className="flex min-w-0 flex-1 items-center gap-2.5">
                    <span className="flex h-5 w-5 shrink-0 items-center justify-center">
                      <DomainBrandIcon host={dom.host} isProxy={dom.isProxy} size={16} />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="u5-mono truncate font-medium text-[var(--u5-ink)]" title={dom.host}>
                        {dom.host}
                      </div>
                      <div className="mt-0.5 flex flex-nowrap items-center gap-2 overflow-hidden text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {brand && (
                          <span className="shrink-0 whitespace-nowrap font-medium text-[var(--u5-ink-2)]">
                            {brand.name}
                          </span>
                        )}
                        <span
                          className={`shrink-0 whitespace-nowrap font-medium ${
                            dom.isProxy ? "text-[var(--u5-blue)]" : "text-[var(--u5-ok)]"
                          }`}
                        >
                          {dom.isProxy ? tr("代理") : tr("直连")}
                        </span>
                        {dom.egress && <span className="min-w-0 truncate">{dom.egress}</span>}
                        <span className="u5-mono shrink-0 whitespace-nowrap">{dom.lastSeenLabel}</span>
                      </div>
                    </div>
                  </div>

                  <div className="hidden w-[160px] shrink-0 md:block">
                    <div className="h-[5px] w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                      <div
                        className={`h-full rounded-full ${dom.isProxy ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-ok)]"}`}
                        style={{ width: `${pct}%` }}
                      />
                    </div>
                  </div>

                  <div className="u5-mono shrink-0 whitespace-nowrap text-right text-[length:var(--u5-fs-sm)]">
                    <div className="font-semibold text-[var(--u5-ink)]">{fmtBytesCompact(dom.totalBytes)}</div>
                    <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      ↑{fmtBytesCompact(dom.upBytes)} ↓{fmtBytesCompact(dom.downBytes)}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
          {aggregatedDomains.length > visibleLimit && (
            <button type="button" onClick={onLoadMore} className="u5-btn u5-btn-secondary mx-auto">
              {tr("展开更多 ({0})", aggregatedDomains.length - visibleLimit)}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

function ClientServicesList({
  aggregatedServices,
  aggregatedDomains,
  maxServiceBytes,
  onDomainQueryChange,
  onTimelineViewChange,
  onApplyOverride,
}: {
  aggregatedServices: AggServiceRow[];
  aggregatedDomains: AggDomainRow[];
  maxServiceBytes: number;
  onDomainQueryChange: (next: string) => void;
  onTimelineViewChange: (next: "slots" | "domains" | "services") => void;
  onApplyOverride: (updates: Record<string, LiveServiceIdentity>) => void;
}) {
  const quickCategories = getQuickCategories();
  const defaultCategory = tr("自定义归类");
  const [expandedSvc, setExpandedSvc] = useState<string | null>(null);
  const [editingHost, setEditingHost] = useState<string | null>(null);
  const [editPattern, setEditPattern] = useState("");
  const [editName, setEditName] = useState("");
  const [editCategory, setEditCategory] = useState(defaultCategory);
  const [savingRule, setSavingRule] = useState(false);

  const openQuickClassify = (host: string, currentName: string, currentCategory: string) => {
    setEditingHost(host);
    setEditPattern(suggestPattern(host));
    setEditName(currentName === tr("其他域名") || currentName === tr("纯 IP / P2P 直连") ? "" : currentName);
    setEditCategory(quickCategories.includes(currentCategory) ? currentCategory : defaultCategory);
  };

  const submitQuickClassify = async () => {
    const pat = editPattern.trim();
    const name = editName.trim();
    if (!pat || !name || !editingHost) return;
    setSavingRule(true);
    const serviceId = `custom-${name.toLowerCase().replace(/[^a-z0-9\u4e00-\u9fa5]+/g, "-")}`;
    const ok = await saveServiceOverride({
      action: "upsert",
      pattern: pat,
      serviceId,
      name,
      category: editCategory,
    });
    setSavingRule(false);
    if (ok) {
      const next: Record<string, LiveServiceIdentity> = {};
      const patClean = pat.toLowerCase().replace(/^\./, "");
      for (const d of aggregatedDomains) {
        const dh = d.host.toLowerCase();
        if (pat.startsWith(".") ? dh === patClean || dh.endsWith(`.${patClean}`) : dh === patClean) {
          next[d.host] = { id: serviceId, name, category: editCategory, source: "custom" };
        }
      }
      next[editingHost] = { id: serviceId, name, category: editCategory, source: "custom" };
      onApplyOverride(next);
      setEditingHost(null);
    }
  };

  if (aggregatedServices.length === 0) {
    return (
      <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] bg-[var(--u5-surface)] py-12 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
        {tr("暂无服务归类记录")}
      </div>
    );
  }

  return (
    <div className="divide-y divide-[var(--u5-hairline)] overflow-hidden rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] bg-[var(--u5-surface)]">
      {aggregatedServices.map((svc) => {
        const pct = Math.max(2, Math.round((svc.totalBytes / maxServiceBytes) * 100));
        const isOpen = expandedSvc === svc.id;
        const isProxyDominant = svc.proxyBytes > svc.directBytes;
        const routeTag =
          svc.proxyBytes > 0 && svc.directBytes > 0
            ? tr("混合")
            : svc.proxyBytes > 0
              ? tr("代理")
              : tr("直连");
        return (
          <div key={svc.id} className="flex flex-col">
            <button
              type="button"
              onClick={() => setExpandedSvc(isOpen ? null : svc.id)}
              className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left text-[length:var(--u5-fs-sm)] transition hover:bg-[var(--u5-hover)]/50"
            >
              <div className="flex min-w-0 flex-1 items-center gap-2.5">
                <ChevronRight
                  size={14}
                  className={`shrink-0 text-[var(--u5-ink-3)] transition-transform ${isOpen ? "rotate-90" : ""}`}
                />
                <span className="flex h-5 w-5 shrink-0 items-center justify-center">
                  <DomainBrandIcon host={svc.iconHost} isProxy={isProxyDominant} size={16} />
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate font-semibold text-[var(--u5-ink)]">{svc.name}</span>
                    <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                      {svc.category}
                    </span>
                  </div>
                  <div className="mt-0.5 flex flex-nowrap items-center gap-2 overflow-hidden text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    <span
                      className={`shrink-0 whitespace-nowrap font-medium ${
                        svc.proxyBytes > 0 && svc.directBytes === 0
                          ? "text-[var(--u5-blue)]"
                          : svc.proxyBytes === 0
                            ? "text-[var(--u5-ok)]"
                            : "text-[var(--u5-warn)]"
                      }`}
                    >
                      {routeTag}
                    </span>
                    <span className="u5-mono shrink-0 whitespace-nowrap">
                      {tr("{0} 个域名", svc.domains.length)}
                    </span>
                    {svc.conns > 0 && (
                      <span className="u5-mono shrink-0 whitespace-nowrap">
                        {tr("{0} 连接", svc.conns)}
                      </span>
                    )}
                    <span className="u5-mono shrink-0 whitespace-nowrap">{svc.lastSeenLabel}</span>
                  </div>
                </div>
              </div>

              <div className="hidden w-[160px] shrink-0 md:block">
                <div className="h-[5px] w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                  <div
                    className={`h-full rounded-full ${isProxyDominant ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-ok)]"}`}
                    style={{ width: `${pct}%` }}
                  />
                </div>
              </div>

              <div className="u5-mono shrink-0 whitespace-nowrap text-right text-[length:var(--u5-fs-sm)]">
                <div className="font-semibold text-[var(--u5-ink)]">{fmtBytesCompact(svc.totalBytes)}</div>
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  ↑{fmtBytesCompact(svc.upBytes)} ↓{fmtBytesCompact(svc.downBytes)}
                </div>
              </div>
            </button>

            {isOpen && (
              <div className="border-t border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-4 py-2 pl-12">
                <div className="divide-y divide-[var(--u5-hairline)]/60">
                  {svc.domains.slice(0, 30).map((dom) => (
                    <div key={dom.host} className="py-1.5 text-[length:var(--u5-fs-xs)]">
                      <div className="flex items-center justify-between gap-3">
                        <button
                          type="button"
                          onClick={() => {
                            onDomainQueryChange(dom.host);
                            onTimelineViewChange("domains");
                          }}
                          className="u5-mono min-w-0 truncate text-left text-[var(--u5-ink-2)] hover:text-[var(--u5-blue)] hover:underline"
                          title={dom.host}
                        >
                          {dom.host}
                        </button>
                        <div className="u5-mono flex shrink-0 items-center gap-2.5 text-[var(--u5-ink-3)]">
                          <button
                            type="button"
                            onClick={() =>
                              editingHost === dom.host
                                ? setEditingHost(null)
                                : openQuickClassify(dom.host, svc.name, svc.category)
                            }
                            className="cursor-pointer rounded px-1.5 py-0.5 font-sans text-[11px] text-[var(--u5-ink-3)] transition hover:bg-[var(--u5-hover)] hover:text-[var(--u5-blue)]"
                            title={tr("自定义此域名/IP的服务归类")}
                          >
                            {tr("归类")}
                          </button>
                          <span className={dom.isProxy ? "text-[var(--u5-blue)]" : "text-[var(--u5-ok)]"}>
                            {dom.isProxy ? tr("代理") : tr("直连")}
                          </span>
                          <span className="font-medium text-[var(--u5-ink)]">
                            {fmtBytesCompact(dom.totalBytes)}
                          </span>
                        </div>
                      </div>
                      {editingHost === dom.host && (
                        <div className="mt-2 flex flex-wrap items-center gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] p-2">
                          <input
                            type="text"
                            value={editPattern}
                            onChange={(e) => setEditPattern(e.target.value)}
                            placeholder={tr("域名后缀(.xxx.com)或IP")}
                            className="u5-mono w-40 rounded border border-[var(--u5-border)] bg-[var(--u5-canvas)] px-2 py-1 text-[11px] text-[var(--u5-ink)]"
                          />
                          <input
                            type="text"
                            value={editName}
                            onChange={(e) => setEditName(e.target.value)}
                            placeholder={tr("服务名称（如：自建服务）")}
                            className="w-36 rounded border border-[var(--u5-border)] bg-[var(--u5-canvas)] px-2 py-1 text-[11px] text-[var(--u5-ink)]"
                          />
                          <select
                            value={editCategory}
                            onChange={(e) => setEditCategory(e.target.value)}
                            className="rounded border border-[var(--u5-border)] bg-[var(--u5-canvas)] px-2 py-1 text-[11px] text-[var(--u5-ink)]"
                          >
                            {quickCategories.map((cat) => (
                              <option key={cat} value={cat}>
                                {cat}
                              </option>
                            ))}
                          </select>
                          <button
                            type="button"
                            disabled={savingRule || !editPattern.trim() || !editName.trim()}
                            onClick={() => void submitQuickClassify()}
                            className="cursor-pointer rounded bg-[var(--u5-blue)] px-2.5 py-1 text-[11px] font-medium text-white disabled:opacity-40"
                          >
                            {savingRule ? tr("保存中…") : tr("保存")}
                          </button>
                          <button
                            type="button"
                            onClick={() => setEditingHost(null)}
                            className="cursor-pointer rounded border border-[var(--u5-border)] px-2 py-1 text-[11px] text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                          >
                            {tr("取消")}
                          </button>
                        </div>
                      )}
                    </div>
                  ))}
                  {svc.domains.length > 30 && (
                    <div className="py-1.5 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {tr("其余 {0} 个域名请在「域名排行」中查看", svc.domains.length - 30)}
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
