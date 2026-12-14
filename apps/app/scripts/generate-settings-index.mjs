import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_APP_ROOT = path.resolve(__dirname, "..");

const CONTROL_COMPONENTS = new Set(["FormField", "DropdownField", "Input", "Select", "Switch", "Checkbox"]);
const HEADING_TAGS = new Set(["h2", "h3", "h4"]);
const GENERIC_SKIP_LABELS = new Set([
  "save",
  "cancel",
  "edit",
  "remove",
  "delete",
  "close",
  "done",
  "back",
  "verify",
  "resend",
  "confirm",
  "connect",
  "disconnect",
]);

function walkFiles(dir, out = []) {
  if (!fs.existsSync(dir)) return out;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name.startsWith(".")) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      walkFiles(full, out);
    } else if (/\.(tsx|ts)$/.test(entry.name) && !entry.name.endsWith(".d.ts")) {
      out.push(full);
    }
  }
  return out;
}

function slugify(str) {
  return String(str)
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

function cleanText(raw) {
  return String(raw || "")
    .replace(/\s+/g, " ")
    .replace(/&amp;/g, "&")
    .trim();
}

function extractStaticString(node) {
  if (!node) return "";
  if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
    return node.text;
  }
  if (ts.isJsxExpression(node) && node.expression) {
    return extractStaticString(node.expression);
  }
  if (ts.isConditionalExpression(node)) {
    return extractStaticString(node.whenTrue) || extractStaticString(node.whenFalse);
  }
  return "";
}

function extractJsxText(node) {
  if (!node) return "";
  const parts = [];
  function visit(n) {
    if (ts.isJsxElement(n)) {
      for (const ch of n.children) visit(ch);
      return;
    }
    if (ts.isJsxFragment(n)) {
      for (const ch of n.children) visit(ch);
      return;
    }
    if (ts.isJsxSelfClosingElement(n)) {
      return;
    }
    if (ts.isJsxText(n)) {
      parts.push(n.getText());
      return;
    }
    if (ts.isStringLiteral(n) || ts.isNoSubstitutionTemplateLiteral(n)) {
      parts.push(n.text);
      return;
    }
    if (ts.isJsxExpression(n) && n.expression) {
      const s = extractStaticString(n.expression);
      if (s) parts.push(s);
      return;
    }
    ts.forEachChild(n, visit);
  }
  visit(node);
  return cleanText(parts.join(" "));
}

function getJsxTagName(openingOrSelfClosing) {
  return openingOrSelfClosing.tagName.getText();
}

function getJsxAttributeValue(attrsNode, attrName) {
  if (!attrsNode) return "";
  for (const prop of attrsNode.properties) {
    if (ts.isJsxAttribute(prop) && prop.name.text === attrName) {
      if (!prop.initializer) return "true";
      return extractStaticString(prop.initializer);
    }
  }
  return "";
}

function parseTabsAndConstants(sourceFiles) {
  const tabs = []; // { id, label }
  const tabComponentMap = new Map(); // componentName -> tabId
  const arrayConstants = new Map(); // varName -> Array<Record<string, string>>

  for (const sf of sourceFiles) {
    function visit(node) {
      // Collect TABS = [{ id, label }, ...]
      if (
        ts.isVariableDeclaration(node) &&
        ts.isIdentifier(node.name) &&
        node.initializer
      ) {
        const varName = node.name.text;
        let expr = node.initializer;
        if (ts.isAsExpression(expr)) expr = expr.expression;
        if (ts.isArrayLiteralExpression(expr)) {
          const items = [];
          for (const el of expr.elements) {
            if (ts.isObjectLiteralExpression(el)) {
              const obj = {};
              for (const prop of el.properties) {
                if (ts.isPropertyAssignment(prop) && (ts.isIdentifier(prop.name) || ts.isStringLiteral(prop.name))) {
                  const key = ts.isIdentifier(prop.name) ? prop.name.text : prop.name.text;
                  const val = extractStaticString(prop.initializer);
                  if (val) obj[key] = val;
                }
              }
              if (Object.keys(obj).length > 0) items.push(obj);
            }
          }
          if (varName === "TABS") {
            for (const it of items) {
              if (it.id && it.label) tabs.push({ id: it.id, label: it.label });
            }
          } else if (items.length > 0) {
            arrayConstants.set(varName, items);
          }
        }
      }

      // Map activeTab === "xyz" && <ComponentName ... />
      if (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.AmpersandAmpersandToken) {
        let tabId = "";
        function findActiveTabEq(n) {
          if (
            ts.isBinaryExpression(n) &&
            (n.operatorToken.kind === ts.SyntaxKind.EqualsEqualsEqualsToken ||
              n.operatorToken.kind === ts.SyntaxKind.EqualsEqualsToken)
          ) {
            const left = n.left.getText();
            const right = extractStaticString(n.right);
            if (left === "activeTab" && right) tabId = right;
          } else {
            ts.forEachChild(n, findActiveTabEq);
          }
        }
        findActiveTabEq(node.left);
        if (tabId) {
          function registerTabComponents(n) {
            if (ts.isJsxSelfClosingElement(n) || ts.isJsxOpeningElement(n)) {
              const compName = getJsxTagName(n);
              if (/^[A-Z]/.test(compName) && !CONTROL_COMPONENTS.has(compName)) {
                tabComponentMap.set(compName, tabId);
              }
            }
            ts.forEachChild(n, registerTabComponents);
          }
          registerTabComponents(node.right);
        }
      }

      ts.forEachChild(node, visit);
    }
    visit(sf);
  }

  return { tabs, tabComponentMap, arrayConstants };
}

function findComponentDeclarations(sourceFiles) {
  const components = new Map(); // name -> { node, filePath }
  for (const sf of sourceFiles) {
    function visit(node) {
      if (ts.isFunctionDeclaration(node) && node.name && /^[A-Z]/.test(node.name.text) && node.body) {
        components.set(node.name.text, { node, filePath: sf.fileName });
      } else if (
        ts.isVariableDeclaration(node) &&
        ts.isIdentifier(node.name) &&
        /^[A-Z]/.test(node.name.text) &&
        node.initializer &&
        (ts.isArrowFunction(node.initializer) || ts.isFunctionExpression(node.initializer))
      ) {
        components.set(node.name.text, { node: node.initializer, filePath: sf.fileName });
      }
      ts.forEachChild(node, visit);
    }
    visit(sf);
  }
  return components;
}

function findFollowingParagraphText(parentJsxElement, headingNode) {
  if (!parentJsxElement || !ts.isJsxElement(parentJsxElement)) return "";
  const children = parentJsxElement.children;
  const idx = children.indexOf(headingNode);
  if (idx === -1) return "";
  for (let i = idx + 1; i < children.length; i++) {
    const ch = children[i];
    if (ts.isJsxText(ch) && !ch.getText().trim()) continue;
    if (ts.isJsxElement(ch) && getJsxTagName(ch.openingElement) === "p") {
      return extractJsxText(ch);
    }
    break;
  }
  return "";
}

export function generateSettingsIndex({ appRoot = DEFAULT_APP_ROOT, silent = false } = {}) {
  const accountDir = path.join(appRoot, "src", "modules", "account");
  const outPath = path.join(accountDir, "settings-index.generated.json");
  const keywordsPath = path.join(accountDir, "settings-keywords.json");

  let synonymsMap = {};
  if (fs.existsSync(keywordsPath)) {
    try {
      synonymsMap = JSON.parse(fs.readFileSync(keywordsPath, "utf8"));
    } catch {
      synonymsMap = {};
    }
  }

  const files = walkFiles(accountDir).sort();
  const sourceFiles = files.map((file) =>
    ts.createSourceFile(file, fs.readFileSync(file, "utf8"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX),
  );

  const { tabs, tabComponentMap, arrayConstants } = parseTabsAndConstants(sourceFiles);
  const tabLabelMap = new Map(tabs.map((t) => [t.id, t.label]));
  const components = findComponentDeclarations(sourceFiles);

  const rawEntries = [];

  // Add tab top-level entries themselves so searching a tab name directly works.
  for (const tab of tabs) {
    rawEntries.push({
      id: `tab-${tab.id}`,
      tabId: tab.id,
      tabLabel: tab.label,
      title: tab.label,
      description: `Open the ${tab.label} settings tab`,
      kind: "tab",
      targetSelector: `[role="tab"]`,
      matchText: tab.label,
      keywords: [tab.id, ...(synonymsMap[tab.id] || []), ...(synonymsMap[tab.label] || [])],
    });
  }

  for (const [compName, tabId] of tabComponentMap.entries()) {
    const comp = components.get(compName);
    if (!comp) continue;
    const tabLabel = tabLabelMap.get(tabId) || tabId;
    const visited = new Set([compName]);

    function walkJsx(node, currentSettingId, parentJsx) {
      let activeSettingId = currentSettingId;

      if (ts.isJsxElement(node)) {
        const tag = getJsxTagName(node.openingElement);
        const explicitId = getJsxAttributeValue(node.openingElement.attributes, "data-setting-id");
        const explicitTitle = getJsxAttributeValue(node.openingElement.attributes, "data-setting-title");
        const explicitDesc = getJsxAttributeValue(node.openingElement.attributes, "data-setting-description");
        const explicitKw = getJsxAttributeValue(node.openingElement.attributes, "data-setting-keywords");

        if (explicitId) activeSettingId = explicitId;

        if (explicitTitle) {
          rawEntries.push({
            id: explicitId || `setting-${tabId}-${slugify(explicitTitle)}`,
            tabId,
            tabLabel,
            title: explicitTitle,
            description: explicitDesc,
            kind: "section",
            targetId: explicitId || undefined,
            matchText: explicitTitle,
            keywords: [
              ...(explicitKw ? explicitKw.split(",").map((s) => s.trim()).filter(Boolean) : []),
              ...(synonymsMap[explicitId] || []),
              ...(synonymsMap[explicitTitle] || []),
            ],
          });
        } else if (HEADING_TAGS.has(tag)) {
          const text = extractJsxText(node);
          if (text && !GENERIC_SKIP_LABELS.has(text.toLowerCase())) {
            const desc = findFollowingParagraphText(parentJsx, node);
            rawEntries.push({
              id: activeSettingId && tag === "h2" ? activeSettingId : `setting-${tabId}-${slugify(text)}`,
              tabId,
              tabLabel,
              title: text,
              description: desc,
              kind: "section",
              targetId: activeSettingId || undefined,
              matchText: text,
              keywords: [
                ...(explicitKw ? explicitKw.split(",").map((s) => s.trim()).filter(Boolean) : []),
                ...(activeSettingId ? synonymsMap[activeSettingId] || [] : []),
                ...(synonymsMap[text] || []),
              ],
            });
          }
        }
      }

      if (ts.isJsxSelfClosingElement(node) || ts.isJsxOpeningElement(node)) {
        const tag = getJsxTagName(node);
        const attrs = node.attributes;
        const explicitId = getJsxAttributeValue(attrs, "data-setting-id");
        const explicitKw = getJsxAttributeValue(attrs, "data-setting-keywords");
        const targetId = explicitId || activeSettingId || undefined;

        if (CONTROL_COMPONENTS.has(tag)) {
          const label =
            cleanText(getJsxAttributeValue(attrs, "label")) ||
            cleanText(getJsxAttributeValue(attrs, "aria-label"));
          const hint = cleanText(getJsxAttributeValue(attrs, "hint"));
          if (label && !label.includes("${") && !GENERIC_SKIP_LABELS.has(label.toLowerCase())) {
            rawEntries.push({
              id: `field-${tabId}-${slugify(label)}`,
              tabId,
              tabLabel,
              title: label,
              description: hint || `${tabLabel} setting`,
              kind: "control",
              targetId,
              matchText: label,
              keywords: [
                ...(explicitKw ? explicitKw.split(",").map((s) => s.trim()).filter(Boolean) : []),
                ...(synonymsMap[label] || []),
              ],
            });
          }
        } else if (
          /^[A-Z]/.test(tag) &&
          !/Modal$/.test(tag) &&
          components.has(tag) &&
          !visited.has(tag)
        ) {
          const childComp = components.get(tag);
          if (!childComp.filePath.includes(`${path.sep}modals${path.sep}`)) {
            visited.add(tag);
            walkJsx(childComp.node, targetId || activeSettingId, null);
          }
        }
      }

      // Expand known list constants referenced inside a tab (e.g. PROVIDER_LIST.map / NOTIFICATION_CATEGORIES.map)
      if (ts.isPropertyAccessExpression(node) && node.name.text === "map" && ts.isIdentifier(node.expression)) {
        const listName = node.expression.text;
        const items = arrayConstants.get(listName);
        if (items) {
          for (const item of items) {
            if (!item.label) continue;
            const title =
              listName === "NOTIFICATION_CATEGORIES"
                ? `${item.label} Notifications`
                : listName === "CONTACT_NOTIFICATION_CATEGORIES"
                ? `${item.label} Household Alerts`
                : item.label;
            rawEntries.push({
              id: `item-${tabId}-${slugify(title)}`,
              tabId,
              tabLabel,
              title,
              description:
                listName === "PROVIDER_LIST"
                  ? `Connect or manage ${item.label} sign-in & sharing`
                  : listName === "CONTACT_NOTIFICATION_CATEGORIES"
                  ? `${item.label} alerts for household contacts`
                  : `${item.label} alerts for your emails and phones`,
              kind: "option",
              targetId: activeSettingId || undefined,
              matchText: item.label,
              keywords: [...(synonymsMap[item.label] || []), ...(synonymsMap[title] || [])],
            });
          }
        }
      }

      const nextParent = ts.isJsxElement(node) ? node : parentJsx;
      ts.forEachChild(node, (child) => walkJsx(child, activeSettingId, nextParent));
    }

    walkJsx(comp.node, "", null);
  }

  // Deduplicate by (tabId, lowercase title), merging descriptions/keywords/targetIds
  const deduped = new Map();
  for (const entry of rawEntries) {
    const key = `${entry.tabId}::${entry.title.toLowerCase()}`;
    const existing = deduped.get(key);
    if (!existing) {
      deduped.set(key, {
        ...entry,
        keywords: Array.from(new Set((entry.keywords || []).filter(Boolean))),
      });
    } else {
      deduped.set(key, {
        ...existing,
        id: existing.kind === "section" ? existing.id : entry.id,
        targetId: existing.targetId || entry.targetId,
        description: existing.description || entry.description,
        keywords: Array.from(new Set([...(existing.keywords || []), ...(entry.keywords || [])])),
      });
    }
  }

  const output = Array.from(deduped.values());
  const jsonText = JSON.stringify(output, null, 2) + "\n";

  let changed = true;
  if (fs.existsSync(outPath)) {
    const prev = fs.readFileSync(outPath, "utf8");
    if (prev === jsonText) changed = false;
  }
  if (changed) {
    fs.writeFileSync(outPath, jsonText, "utf8");
  }
  if (!silent) {
    console.log(
      `Generated ${path.relative(appRoot, outPath)} (${output.length} entries across ${tabs.length} tabs).`,
    );
  }
  return { entries: output, outPath, changed };
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  generateSettingsIndex();
}
