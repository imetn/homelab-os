import { useCallback, useEffect, useState } from "react";

const STORAGE_KEY = "hl-mask-wan-ip";
const EVENT_NAME = "homelab:privacy-change";

export function getMaskWanIp(): boolean {
  if (typeof window === "undefined") return false;
  try {
    return window.localStorage.getItem(STORAGE_KEY) === "1";
  } catch {
    return false;
  }
}

export function setMaskWanIp(on: boolean): void {
  if (typeof window === "undefined") return;
  try {
    if (on) window.localStorage.setItem(STORAGE_KEY, "1");
    else window.localStorage.removeItem(STORAGE_KEY);
  } catch {
    // ignore storage errors
  }
  window.dispatchEvent(new CustomEvent(EVENT_NAME, { detail: on }));
}

export function useMaskWanIp(): [boolean, (next: boolean) => void] {
  const [masked, setMasked] = useState<boolean>(() => getMaskWanIp());
  useEffect(() => {
    const onChange = () => setMasked(getMaskWanIp());
    window.addEventListener(EVENT_NAME, onChange);
    window.addEventListener("storage", onChange);
    return () => {
      window.removeEventListener(EVENT_NAME, onChange);
      window.removeEventListener("storage", onChange);
    };
  }, []);
  const update = useCallback((next: boolean) => {
    setMaskWanIp(next);
  }, []);
  return [masked, update];
}

function isPrivateOrLocalIp(ip: string): boolean {
  if (
    ip.startsWith("192.168.") ||
    ip.startsWith("10.") ||
    ip.startsWith("127.") ||
    ip.startsWith("169.254.")
  ) {
    return true;
  }
  const m172 = /^172\.(\d+)\./.exec(ip);
  if (m172) {
    const n = Number(m172[1]);
    if (n >= 16 && n <= 31) return true;
  }
  const m100 = /^100\.(\d+)\./.exec(ip);
  if (m100) {
    const n = Number(m100[1]);
    if (n >= 64 && n <= 127) return true;
  }
  return false;
}

/**
 * Masks public IPv4/IPv6 addresses for screenshot sharing (e.g. 58.32.33.139 -> 58.32.*.*).
 * Leaves private LAN/VPN IPs untouched.
 */
export function maskPublicIp(raw?: string | null, masked = getMaskWanIp()): string {
  const text = (raw ?? "").trim();
  if (!text || !masked) return text;
  // Replace any public IPv4 inside the string (handles plain IPs and "58.32.33.139/32" or "WAN1 · 58.32.33.139").
  const v4 = text.replace(/\b(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\b/g, (full, a, b) => {
    if (isPrivateOrLocalIp(full)) return full;
    return `${a}.${b}.*.*`;
  });
  if (v4 !== text) return v4;
  // Fallback for public IPv6
  if (text.includes(":") && !/^(fe80|fc|fd|::1)/i.test(text)) {
    const parts = text.split(":");
    if (parts.length >= 3) return `${parts[0]}:${parts[1]}:*:*`;
  }
  return text;
}
