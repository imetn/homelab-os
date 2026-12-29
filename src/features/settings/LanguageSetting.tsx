import { useState } from "react";
import {
  currentLang,
  readLangPreference,
  resolveLang,
  saveLangPreference,
  tr,
  type LangPreference,
} from "../../i18n/index.ts";
import { UniFiSelect } from "../../components/v5/UniFiPrimitives";

// Each language is written in itself, so it can be found from the other one.
const OPTIONS: Array<{ value: LangPreference; label: string }> = [
  { value: "zh", label: "中文" },
  { value: "en", label: "English" },
  { value: "vi", label: "Tiếng Việt" },
  { value: "ja", label: "日本語" },
  { value: "auto", label: tr("自动") },
];

export function LanguageSetting() {
  const [pref, setPref] = useState(readLangPreference);
  const change = (next: LangPreference) => {
    if (!saveLangPreference(next)) return;
    setPref(next);
    if (resolveLang(next, navigator.languages) !== currentLang()) window.location.reload();
  };
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <span className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{tr("语言")}</span>
      <UniFiSelect
        ariaLabel={tr("语言")}
        value={pref}
        onChange={change}
        options={OPTIONS}
        className="w-[152px]"
      />
    </div>
  );
}
