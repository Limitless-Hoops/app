import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { generateSettingsIndex } from "./generate-settings-index.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const APP_ROOT = path.resolve(__dirname, "..");

test("generateSettingsIndex indexes all 6 tabs, sections, controls, and synonyms", () => {
  const { entries } = generateSettingsIndex({ appRoot: APP_ROOT, silent: true });
  const titles = new Set(entries.map((e) => e.title));

  for (const expected of [
    "Personal Information",
    "Login & Security",
    "Household & Contacts",
    "Notifications",
    "Subscription & Billing",
    "Advanced",
    "First Name",
    "Last Name",
    "Date of Birth",
    "Gender",
    "Email Addresses",
    "Phone Numbers",
    "Linked Accounts",
    "Emergency Recovery Codes",
    "Dependents",
    "Billing Notifications",
    "Delete Account",
  ]) {
    assert.ok(titles.has(expected), `Expected indexed entry "${expected}"`);
  }

  const recoveryCodes = entries.find((e) => e.title === "Emergency Recovery Codes");
  assert.ok(recoveryCodes?.keywords?.includes("2fa"), "Expected 2fa synonym merged");
  assert.equal(recoveryCodes?.targetId, "recovery-codes");
});

test("generateSettingsIndex automatically discovers newly added controls in future tabs without manual config", () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "lh-settings-test-"));
  try {
    const accountDir = path.join(tmpDir, "src", "modules", "account", "pages");
    fs.mkdirSync(accountDir, { recursive: true });
    fs.copyFileSync(
      path.join(APP_ROOT, "src", "modules", "account", "pages", "AccountPage.tsx"),
      path.join(accountDir, "AccountPage.tsx"),
    );

    const original = fs.readFileSync(path.join(accountDir, "AccountPage.tsx"), "utf8");
    const injected = original.replace(
      "export default function AccountPage()",
      `function PersonalInfoTabExtra() { return <FormField label="Future Jersey Size" hint="Preferred jersey size" />; }\nexport default function AccountPage()`,
    ).replace(
      "{activeTab === \"personal\"       && <PersonalInfoTab household={household} />}",
      "{activeTab === \"personal\"       && <><PersonalInfoTab household={household} /><PersonalInfoTabExtra /></>}",
    );
    fs.writeFileSync(path.join(accountDir, "AccountPage.tsx"), injected, "utf8");

    const { entries } = generateSettingsIndex({ appRoot: tmpDir, silent: true });
    const added = entries.find((e) => e.title === "Future Jersey Size");
    assert.ok(added, "Expected newly added Future Jersey Size control to be indexed automatically");
    assert.equal(added.tabId, "personal");
    assert.equal(added.description, "Preferred jersey size");
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
