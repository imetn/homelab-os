import { activateLang, readLangPreference, resolveLang } from "./index.ts";

const TEXT_LOADERS = {
  en: () => import("./en.ts").then((m) => m.EN),
  vi: () => import("./vi.ts").then((m) => m.VI),
  ja: () => import("./ja.ts").then((m) => m.JA),
};

const SERVER_LOADERS = {
  en: () => import("./server-en.ts").then((m) => m.SERVER_EN),
  vi: () => import("./server-vi.ts").then((m) => m.SERVER_VI),
  ja: () => import("./server-ja.ts").then((m) => m.SERVER_JA),
};

/** Picks the language and loads its texts. Must finish before the app modules are imported. */
export async function bootLang(): Promise<void> {
  const next = resolveLang(readLangPreference(), navigator.languages ?? [navigator.language]);
  if (next === "zh") return;
  try {
    const [texts, serverTexts, { createServerTranslator }] = await Promise.all([
      TEXT_LOADERS[next](),
      SERVER_LOADERS[next](),
      import("./server.ts"),
    ]);
    activateLang(next, texts, createServerTranslator(serverTexts));
    document.documentElement.lang = next;
    document.querySelector('link[rel="manifest"]')?.setAttribute("href", `/manifest-${next}.json`);
  } catch (err) {
    // The console must stay usable without its dictionary.
    console.warn(`[i18n] ${next} texts failed to load:`, err);
  }
}
