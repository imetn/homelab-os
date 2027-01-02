import { useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchServiceRules,
  saveServiceOverride,
  saveServiceSources,
  syncServiceSources,
  type ServiceClassifierStatus,
  type ServiceOverrideRule,
} from "../../engine/api/telemetryApi";

function getPresets() {
  return [
    {
      id: "metacubex",
      label: tr("MetaCubeX 官方"),
      geositeUrl: "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat",
      asnUrl: "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/GeoLite2-ASN.mmdb",
    },
    {
      id: "ghproxy",
      label: tr("gh-proxy 镜像加速"),
      geositeUrl: "https://gh-proxy.org/https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat",
      asnUrl: "https://gh-proxy.org/https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/GeoLite2-ASN.mmdb",
    },
  ];
}

function fmtIsoShort(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getMonth() + 1}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function ServiceRulesPanel() {
  const presets = getPresets();
  const [status, setStatus] = useState<ServiceClassifierStatus | null>(null);
  const [overrides, setOverrides] = useState<ServiceOverrideRule[]>([]);
  const [geositeUrl, setGeositeUrl] = useState(presets[0].geositeUrl);
  const [asnUrl, setAsnUrl] = useState(presets[0].asnUrl);
  const [autoUpdateHours, setAutoUpdateHours] = useState(168);
  const [saving, setSaving] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    let active = true;
    void fetchServiceRules().then((res) => {
      if (!active || !res?.ok) return;
      setStatus(res.status);
      setOverrides(res.overrides || []);
      if (res.sources) {
        if (res.sources.geositeUrl) setGeositeUrl(res.sources.geositeUrl);
        if (res.sources.asnUrl) setAsnUrl(res.sources.asnUrl);
        if (typeof res.sources.autoUpdateHours === "number") setAutoUpdateHours(res.sources.autoUpdateHours);
      }
    });
    return () => {
      active = false;
    };
  }, []);

  const handleSave = async () => {
    setSaving(true);
    setMsg(null);
    const res = await saveServiceSources({ geositeUrl, asnUrl, autoUpdateHours });
    setSaving(false);
    if (res?.ok) {
      setStatus(res.status);
      setMsg({ ok: true, text: tr("订阅源配置已保存") });
    } else {
      setMsg({ ok: false, text: tr("保存失败，请检查 URL 格式") });
    }
  };

  const handleSync = async () => {
    setSyncing(true);
    setMsg(null);
    await saveServiceSources({ geositeUrl, asnUrl, autoUpdateHours });
    const res = await syncServiceSources();
    setSyncing(false);
    if (res) {
      setStatus(res.status);
      const okParts: string[] = [];
      const errParts: string[] = [];
      if (res.sync?.geositeOk) okParts.push("GeoSite");
      else if (res.sync?.geositeError) errParts.push(`GeoSite(${res.sync.geositeError})`);
      if (res.sync?.asnOk) okParts.push("ASN");
      else if (res.sync?.asnError) errParts.push(`ASN(${res.sync.asnError})`);
      if (errParts.length === 0) {
        setMsg({ ok: true, text: tr("规则库更新成功：{0}", okParts.join(" + ") || tr("完成")) });
      } else {
        setMsg({
          ok: okParts.length > 0,
          text:
            okParts.length > 0
              ? tr("成功: {0} · 失败: {1}", okParts.join("+"), errParts.join("; "))
              : tr("失败: {0}", errParts.join("; ")),
        });
      }
    } else {
      setMsg({ ok: false, text: tr("拉取超时或网络异常，请尝试切换镜像源") });
    }
  };

  const handleDeleteOverride = async (pattern: string) => {
    const ok = await saveServiceOverride({ action: "delete", pattern });
    if (ok) {
      setOverrides((prev) => prev.filter((r) => r.pattern !== pattern));
      setStatus((prev) => (prev ? { ...prev, customCount: Math.max(0, prev.customCount - 1) } : prev));
    }
  };

  return (
    <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="u5-sec-title">{tr("服务归类规则源（GeoSite / ASN）")}</span>
        <div className="flex flex-wrap items-center gap-1.5">
          {presets.map((p) => (
            <button
              key={p.id}
              type="button"
              onClick={() => {
                setGeositeUrl(p.geositeUrl);
                setAsnUrl(p.asnUrl);
              }}
              className="cursor-pointer rounded-full border border-[var(--u5-border)] bg-[var(--u5-subtle)] px-2.5 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] transition hover:border-[var(--u5-blue)]/50 hover:text-[var(--u5-blue)]"
            >
              {p.label}
            </button>
          ))}
        </div>
      </div>

      {/* Live Engine Status */}
      <div className="grid grid-cols-1 gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 p-3 text-[length:var(--u5-fs-xs)] sm:grid-cols-3">
        <div className="flex flex-col gap-0.5">
          <span className="text-[var(--u5-ink-3)]">GeoSite.dat</span>
          <span className={`font-medium ${status?.geositeLoaded ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
            {status?.geositeLoaded
              ? tr("已加载 · {0} 类 / {1} 条", status.geositeCodes, status.geositeRules)
              : tr("未加载")}
          </span>
          <span className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]" title={status?.geositePath}>
            {status?.geositePath || tr("点击下方立即拉取")} · {fmtIsoShort(status?.geositeUpdated)}
          </span>
        </div>

        <div className="flex flex-col gap-0.5">
          <span className="text-[var(--u5-ink-3)]">ASN.mmdb</span>
          <span className={`font-medium ${status?.asnLoaded ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
            {status?.asnLoaded ? tr("已加载（纯 IP 自动归类）") : tr("未加载")}
          </span>
          <span className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]" title={status?.asnPath}>
            {status?.asnPath || tr("点击下方立即拉取")} · {fmtIsoShort(status?.asnUpdated)}
          </span>
        </div>

        <div className="flex flex-col gap-0.5">
          <span className="text-[var(--u5-ink-3)]">{tr("自定义覆盖规则")}</span>
          <span className="font-medium text-[var(--u5-ink)]">
            {tr("{0} 条规则生效中", status?.customCount ?? overrides.length)}
          </span>
          <span className="text-[11px] text-[var(--u5-ink-3)]">
            {tr("可在终端详情「服务归类」中一键添加")}
          </span>
        </div>
      </div>

      {/* Subscription URL Form */}
      <div className="flex flex-col gap-3 text-[length:var(--u5-fs-sm)]">
        <label className="flex flex-col gap-1">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("GeoSite.dat 订阅源 URL")}</span>
          <input
            type="url"
            value={geositeUrl}
            onChange={(e) => setGeositeUrl(e.target.value)}
            className="u5-mono w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
          />
        </label>

        <label className="flex flex-col gap-1">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("ASN.mmdb 订阅源 URL")}</span>
          <input
            type="url"
            value={asnUrl}
            onChange={(e) => setAsnUrl(e.target.value)}
            className="u5-mono w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
          />
        </label>

        <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
          <label className="flex items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            <span>{tr("自动更新周期")}</span>
            <select
              value={autoUpdateHours}
              onChange={(e) => setAutoUpdateHours(Number(e.target.value))}
              className="rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
            >
              <option value={0}>{tr("关闭（仅复用本地/Nikki）")}</option>
              <option value={24}>{tr("每天（24 小时）")}</option>
              <option value={168}>{tr("每周（7 天）")}</option>
            </select>
          </label>

          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={saving || syncing}
              onClick={() => void handleSave()}
              className="u5-btn u5-btn-secondary cursor-pointer text-[length:var(--u5-fs-xs)] disabled:opacity-50"
            >
              {saving ? tr("保存中…") : tr("保存配置")}
            </button>
            <button
              type="button"
              disabled={syncing || saving}
              onClick={() => void handleSync()}
              className="u5-btn u5-btn-primary cursor-pointer text-[length:var(--u5-fs-xs)] disabled:opacity-50"
            >
              {syncing ? tr("正在拉取校验…") : tr("立即拉取并更新")}
            </button>
          </div>
        </div>

        {msg && (
          <div
            className={`rounded-[var(--u5-r-xs)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] ${
              msg.ok ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
            }`}
          >
            {msg.text}
          </div>
        )}
      </div>

      {/* Custom Overrides List */}
      {overrides.length > 0 && (
        <div className="flex flex-col gap-1.5 pt-1">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("已保存的自定义归类")}
          </span>
          <div className="divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)]">
            {overrides.map((r) => (
              <div
                key={r.pattern}
                className="flex items-center justify-between gap-2 px-3 py-1.5 text-[length:var(--u5-fs-xs)]"
              >
                <div className="flex min-w-0 items-center gap-2">
                  <span className="u5-mono truncate font-medium text-[var(--u5-ink)]">{r.pattern}</span>
                  <span className="text-[var(--u5-ink-3)]">→</span>
                  <span className="truncate font-medium text-[var(--u5-blue)]">{r.name}</span>
                  <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{r.category}</span>
                </div>
                <button
                  type="button"
                  onClick={() => void handleDeleteOverride(r.pattern)}
                  className="shrink-0 cursor-pointer text-[var(--u5-ink-3)] hover:text-[var(--u5-bad)]"
                >
                  {tr("删除")}
                </button>
              </div>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
