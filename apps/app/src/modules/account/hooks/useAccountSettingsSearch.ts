import { useCallback, useMemo, useRef } from "react";
import type { SearchBarItem } from "@lh/ui";
import settingsIndexJson from "../settings-index.generated.json";
import { useAuth } from "@/modules/auth/contexts/auth-context";
import { useNotificationCenter } from "@/modules/notifications/notification-center-context";

export interface GeneratedSettingEntry {
  id: string;
  tabId: string;
  tabLabel: string;
  title: string;
  description?: string;
  kind: "tab" | "section" | "control" | "option" | "record";
  targetId?: string;
  targetSelector?: string;
  matchText?: string;
  keywords?: string[];
}

export interface AccountSearchResultItem extends SearchBarItem {
  entry: GeneratedSettingEntry;
}

const STATIC_ENTRIES = settingsIndexJson as GeneratedSettingEntry[];

function normalize(val: string | undefined): string {
  return (val || "").trim().toLowerCase();
}

function scoreEntry(entry: GeneratedSettingEntry, rawQuery: string): number {
  const q = normalize(rawQuery);
  if (!q) {
    // When focused with empty query, surface top-level sections & tabs cleanly.
    return entry.kind === "tab" ? 10 : entry.kind === "section" ? 5 : 0;
  }

  const tokens = q.split(/\s+/).filter(Boolean);
  const title = normalize(entry.title);
  const desc = normalize(entry.description);
  const tabLabel = normalize(entry.tabLabel);
  const keywords = (entry.keywords || []).map(normalize);
  const haystack = [title, desc, tabLabel, ...keywords].join(" ");

  if (!tokens.every((tok) => haystack.includes(tok))) {
    return 0;
  }

  let score = 10;
  if (title === q) score += 100;
  else if (title.startsWith(q)) score += 60;
  else if (title.includes(q)) score += 40;

  if (keywords.some((k) => k === q || k.startsWith(q))) score += 35;
  if (keywords.some((k) => k.includes(q))) score += 20;
  if (tabLabel.includes(q)) score += 10;
  if (desc.includes(q)) score += 5;

  if (entry.kind === "section") score += 4;
  if (entry.kind === "control") score += 3;
  return score;
}

function findSettingDomTarget(
  container: HTMLElement,
  entry: GeneratedSettingEntry,
): HTMLElement | null {
  if (entry.targetId) {
    const bySettingId = container.querySelector<HTMLElement>(
      `[data-setting-id="${CSS.escape(entry.targetId)}"]`,
    );
    if (bySettingId) {
      // If looking for a nested control/heading by matchText inside a section, try finding the specific element first
      if (entry.kind === "control" && entry.matchText) {
        const innerControl = findElementByLabelOrHeading(bySettingId, entry.matchText);
        if (innerControl) return innerControl;
      }
      return bySettingId;
    }
  }

  if (entry.matchText) {
    const found = findElementByLabelOrHeading(container, entry.matchText);
    if (found) return found;
  }

  return null;
}

function findElementByLabelOrHeading(root: HTMLElement, matchText: string): HTMLElement | null {
  const needle = normalize(matchText);
  if (!needle) return null;

  // 1. Check labels / aria-labels (ideal for controls and switches)
  const labels = root.querySelectorAll<HTMLElement>("label, [aria-label]");
  for (const el of labels) {
    const txt = normalize(el.textContent || el.getAttribute("aria-label") || "");
    if (txt === needle || txt.includes(needle)) {
      return el.closest<HTMLElement>("[data-setting-id], div") || el;
    }
  }

  // 2. Check headings & paragraphs inside settings sections/cards
  const headings = root.querySelectorAll<HTMLElement>("h2, h3, h4, p");
  for (const el of headings) {
    const txt = normalize(el.textContent);
    if (txt === needle || txt.includes(needle)) {
      return el.closest<HTMLElement>("[data-setting-id], section, div") || el;
    }
  }

  return null;
}

export function useAccountSettingsSearch(activeTab: string, setActiveTab: (tab: string) => void) {
  const { session, household } = useAuth();
  const { accountRecommendationsCount, dismissedCount } = useNotificationCenter();
  const highlightTimerRef = useRef<number | null>(null);

  const allEntries = useMemo<GeneratedSettingEntry[]>(() => {
    const runtime: GeneratedSettingEntry[] = [];

    if (accountRecommendationsCount > 0 || dismissedCount > 0) {
      runtime.push({
        id: "live-account-recommendations",
        tabId: activeTab,
        tabLabel: "Recommendations",
        title: "Account Recommendations",
        description:
          accountRecommendationsCount > 0
            ? `${accountRecommendationsCount} suggested checkup item${accountRecommendationsCount > 1 ? "s" : ""}`
            : "Review dismissed account recommendations",
        kind: "section",
        targetId: "recommendations",
        matchText: "Account Recommendations",
        keywords: ["recommendations", "checkup", "health", "suggestions", "recommended"],
      });
    }

    for (const em of session?.user?.emails || []) {
      if (!em.email) continue;
      runtime.push({
        id: `live-email-${em.id}`,
        tabId: "security",
        tabLabel: "Login & Security",
        title: em.email,
        description: em.is_primary ? "Primary account email" : "Secondary account email",
        kind: "record",
        targetId: "emails",
        matchText: em.email,
        keywords: ["email", em.is_primary ? "primary" : "secondary"],
      });
    }

    for (const ph of session?.user?.phones || []) {
      if (!ph.phone) continue;
      runtime.push({
        id: `live-phone-${ph.id}`,
        tabId: "security",
        tabLabel: "Login & Security",
        title: ph.phone,
        description: ph.is_primary ? "Primary account phone" : "Secondary account phone",
        kind: "record",
        targetId: "phones",
        matchText: ph.phone,
        keywords: ["phone", "sms", ph.is_primary ? "primary" : "secondary"],
      });
    }

    for (const dep of household?.players || []) {
      const fullName = `${dep.first_name} ${dep.last_name}`.trim();
      runtime.push({
        id: `live-player-${dep.id}`,
        tabId: "household",
        tabLabel: "Household & Contacts",
        title: fullName,
        description: dep.graduation_year
          ? `Dependent • Grad Year ${dep.graduation_year}`
          : "Household dependent",
        kind: "record",
        targetId: "dependents",
        matchText: fullName,
        keywords: ["dependent", "kid", "player", dep.graduation_year || ""].filter(Boolean),
      });
    }

    for (const contact of household?.contacts || []) {
      const fullName = `${contact.first_name} ${contact.last_name}`.trim();
      runtime.push({
        id: `live-contact-${contact.id}`,
        tabId: "household",
        tabLabel: "Household & Contacts",
        title: fullName,
        description: [contact.email, contact.phone].filter(Boolean).join(" • ") || "Household contact",
        kind: "record",
        targetId: "household-contacts",
        matchText: fullName,
        keywords: [
          "household contact",
          "guardian",
          contact.email || "",
          contact.phone || "",
          contact.allow_recovery ? "recovery contact" : "",
        ].filter(Boolean),
      });
    }

    return [...STATIC_ENTRIES, ...runtime];
  }, [accountRecommendationsCount, activeTab, dismissedCount, household?.contacts, household?.players, session?.user?.emails, session?.user?.phones]);

  const getFilteredItems = (query: string): AccountSearchResultItem[] => {
    const ranked = allEntries
      .map((entry) => ({ entry, score: scoreEntry(entry, query) }))
      .filter((x) => x.score > 0)
      .sort((a, b) => b.score - a.score || a.entry.title.localeCompare(b.entry.title));

    return ranked.map(({ entry }) => ({
      id: entry.id,
      title: entry.title,
      description: entry.description,
      group: entry.kind === "record" ? "Your Household & Account" : entry.tabLabel,
      badge: entry.tabLabel,
      keywords: entry.keywords,
      entry,
    }));
  };

  const jumpToSetting = useCallback((item: AccountSearchResultItem) => {
    const { entry } = item;
    if (entry.tabId && activeTab !== entry.tabId) {
      setActiveTab(entry.tabId);
    }

    const applyFocusAndHighlight = (attempt = 0) => {
      const container = document.getElementById("account-settings-content");
      if (!container) return;

      const target = findSettingDomTarget(container, entry);
      if (!target) {
        if (attempt < 5) {
          window.setTimeout(() => applyFocusAndHighlight(attempt + 1), 60);
        }
        return;
      }

      target.scrollIntoView({ behavior: "smooth", block: "center" });

      if (entry.kind === "control") {
        const focusable = target.querySelector<HTMLElement>("input, select, button, [tabindex]");
        focusable?.focus({ preventScroll: true });
      }

      // Trigger highlight pulse cleanly
      target.classList.remove("lh-setting-highlight");
      void target.offsetWidth;
      target.classList.add("lh-setting-highlight");

      if (highlightTimerRef.current) {
        window.clearTimeout(highlightTimerRef.current);
      }
      highlightTimerRef.current = window.setTimeout(() => {
        target.classList.remove("lh-setting-highlight");
      }, 1900);
    };

    window.requestAnimationFrame(() => applyFocusAndHighlight(0));
  }, [activeTab, setActiveTab]);

  return { getFilteredItems, jumpToSetting };
}
