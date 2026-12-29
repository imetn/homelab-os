import { APS, byMac, devices, moves, ssidOf, type Device } from "./home.ts";
import { DAY, HOUR, T0, rnd, sec, stamp, t } from "./util.ts";

interface ClientEvent {
  ts: number; time: string; mac: string; ip: string; name: string; kind: string; detail: string;
  uplink: string; ssid: string; band: string; rssiDbm: number; durationSec?: number;
}
interface AuditEvent { id: string; ts: number; category: string; level: string; summary: string; fields: Record<string, string> }
export interface Entry { id: string; ts: number; client?: ClientEvent; audit?: AuditEvent }

const node = (ap: number, d: Device): string => (d.port ? "router" : APS[ap - 1].id);

export function clientEvents(from: number, to: number): ClientEvent[] {
  return moves(from, to).map(({ ts, device: d, kind, from: a, to: b, awaySec }) => ({
    ts: sec(ts), time: stamp(ts), mac: d.mac, ip: d.ip, name: d.name, kind,
    detail: kind === "roam" ? t(`漫游：${APS[a - 1].name} → ${APS[b - 1].name}`, `Roamed: ${APS[a - 1].name} → ${APS[b - 1].name}`, `Chuyển vùng: ${APS[a - 1].name} → ${APS[b - 1].name}`, `ローミング: ${APS[a - 1].name} → ${APS[b - 1].name}`) : "",
    uplink: node(b, d), ssid: ssidOf(d), band: d.band, rssiDbm: d.dbm ?? 0, ...(kind === "offline" ? { durationSec: awaySec } : {}),
  }));
}

const audits: AuditEvent[] = [];
let nextAudit = 0;
const audit = (ts: number, category: string, level: string, summary: string, fields: Record<string, string> = {}): void => {
  audits.push({ id: `a${nextAudit++}`, ts, category, level, summary, fields });
};
/** What the visitor just did shows up in the time machine, as it would on a real gateway. */
export const record = (summary: string, fields?: Record<string, string>): void => audit(Date.now(), "operation", "notice", summary, fields);

const video = t("视频", "Video", "Video", "動画"), dev = t("开发", "Dev", "Dev", "開発");
const node1 = t("新加坡 03", "Singapore 03", "Singapore 03", "シンガポール 03"), node2 = t("东京 01", "Tokyo 01", "Tokyo 01", "東京 01");
audit(T0 - 26 * 60e3, "operation", "notice", t(`切换代理分组 ${video} -> ${node2}`, `Proxy group ${video} switched to ${node2}`, `Chuyển nhóm proxy ${video} -> ${node2}`, `プロキシグループ ${video} を ${node2} に切り替え`), { from: node1, to: node2 });
audit(T0 - 3.2 * HOUR, "autopilot", "notice", t(`自动切换 ${video}`, `${video} switched automatically`, `Tự động chuyển ${video}`, `${video} を自動切り替え`), { from: node1, to: node2, reason: t("节点连续超时", "Node timed out repeatedly", "Node liên tục quá thời gian chờ", "ノードが繰り返しタイムアウト") });
audit(T0 - 7.4 * HOUR, "wan", "notice", t("WAN 探测恢复", "WAN probe recovered", "Kiểm tra WAN đã khôi phục", "WAN プローブが回復"), { reason: t("中断 4 分钟", "Down for 4 minutes", "Gián đoạn 4 phút", "4 分間中断") });
audit(T0 - 7.4 * HOUR - 4 * 60e3, "wan", "warn", t("WAN 连续探测失败", "WAN probes failing", "Kiểm tra WAN liên tục thất bại", "WAN プローブが連続失敗"), { reason: t("3 次探测无响应", "3 probes unanswered", "3 lần thăm dò không phản hồi", "3 回のプローブが無応答") });
for (let day = 0; day < 90; day++) {
  const n = 3 + Math.floor(4 * rnd(200, day));
  for (let i = 0; i < n; i++) {
    const ts = T0 - day * DAY - (0.5 + 22 * rnd(201 + i, day)) * HOUR, r = rnd(220 + i, day);
    if (r < 0.4) audit(ts, "operation", "notice", [t("调整风扇控制策略", "Fan control changed", "Đã điều chỉnh chính sách điều khiển quạt", "ファン制御ポリシーを調整"), t("提交 SQM 带宽队列变更", "SQM bandwidth changed", "Đã gửi thay đổi hàng đợi băng thông SQM", "SQM 帯域キューを変更"), t("修改设备别名", "Device renamed", "Đã sửa bí danh thiết bị", "デバイスのエイリアスを変更"), t("刷新代理规则集 12/12", "Proxy rule sets refreshed 12/12", "Đã làm mới bộ quy tắc proxy 12/12", "プロキシルールセットを更新 12/12")][i % 4]);
    else if (r < 0.65) audit(ts, "autopilot", "notice", t(`自动切换 ${i % 2 ? dev : video}`, `${i % 2 ? dev : video} switched automatically`, `Tự động chuyển ${i % 2 ? dev : video}`, `${i % 2 ? dev : video} を自動切り替え`), { from: node1, to: node2, reason: t("节点连续超时", "Node timed out repeatedly", "Node liên tục quá thời gian chờ", "ノードが繰り返しタイムアウト") });
    else if (r < 0.88) { const name = ["jellyfin", "immich-server", "caddy"][i % 3]; audit(ts, "container", "info", t(`容器 ${name} 开始运行`, `Container ${name} started`, `Container ${name} bắt đầu chạy`, `コンテナ ${name} が起動しました`)); }
    else audit(ts, "wan", "notice", i % 2 ? t("PPPoE 重拨", "PPPoE redial", "PPPoE quay số lại", "PPPoE 再ダイヤル") : t("IPv6 前缀变化", "IPv6 prefix changed", "Tiền tố IPv6 đã thay đổi", "IPv6 プレフィックス変更"));
  }
}

export function auditPage(q: URLSearchParams): Record<string, unknown> {
  const since = Number(q.get("since")) || 0, category = q.get("category"), levels = q.get("level")?.split(",");
  const inTime = audits.filter((a) => a.ts >= since && (!category || a.category === category));
  const counts: Record<string, number> = {};
  for (const a of inTime) counts[a.level] = (counts[a.level] ?? 0) + 1;
  const rows = inTime.filter((a) => !levels || levels.includes(a.level)).sort((a, b) => b.ts - a.ts);
  const start = q.get("before") ? rows.findIndex((a) => a.id === q.get("before")) + 1 : 0;
  const page = rows.slice(start, start + 50);
  return { events: page, counts, complete: true, dropped: 0, failed: 0, ...(start + 50 < rows.length ? { next: page.at(-1)!.id } : {}) };
}

export function timeline(q: URLSearchParams): Record<string, unknown> {
  const since = Math.max(Number(q.get("since")) || 0, T0 - 90 * DAY), until = Math.min(Number(q.get("until")) || Infinity, Date.now());
  const d = byMac(q.get("mac"));
  const entries: Entry[] = [
    ...clientEvents(since, until).map((client) => ({ id: `c${client.mac}${client.ts}${client.kind}`, ts: client.ts * 1000, client })),
    ...audits.filter((a) => a.ts >= since && a.ts <= until).map((a) => ({ id: `t${a.id}`, ts: a.ts, audit: a })),
  ];
  return { ok: true, next: 0, devicesSince: 0, entries: entries.filter((e) => !q.get("mac") || (d && (e.client?.mac ?? e.audit?.fields.target) === d.mac)).sort((a, b) => b.ts - a.ts) };
}

export function clientAudit(q: URLSearchParams): Record<string, unknown> {
  const now = Date.now(), hours = { "1h": 1, "6h": 6, "24h": 24, "7d": 168, "30d": 720, "90d": 2160 }[q.get("window") ?? ""] ?? 24;
  const d = byMac(q.get("mac")) ?? devices.find((x) => x.ip === q.get("ip"));
  const proxied = t("香港 02", "Hong Kong 02", "Hồng Kông 02", "香港 02");
  return {
    ok: true, window: q.get("window"), mac: q.get("mac"), ip: q.get("ip"), retentionDays: 90,
    meta: { firstSeen: sec(now) - 80 * 86400, lastSeen: sec(now), onlineSince: sec(now) - 1200 },
    events: clientEvents(now - hours * HOUR, now).filter((e) => e.mac === d?.mac),
    timeline: [{ ts: sec(now) - 600, domains: ([["www.bilibili.com", 1.9e9, 2.1e7, 0], ["www.youtube.com", 1.2e9, 1.4e7, 1], ["gateway.icloud.com", 4.2e8, 1.6e8, 0], ["music.163.com", 2.3e8, 3e6, 0], ["www.wikipedia.org", 6e7, 2e6, 1], ["github.com", 4e7, 3e6, 1]] as const).map(([h, down, u, p]) => ({ h, d: down, u, c: 40, e: p ? proxied : "DIRECT", p: !!p })) }],
    storage: {},
  };
}
