import path from "node:path";
import { generateSettingsIndex } from "./scripts/generate-settings-index.mjs";

interface MinimalServer {
  watcher: {
    add: (paths: string) => void;
    on: (event: string, listener: (filePath: string) => void) => void;
  };
}

export function settingsSearchIndexPlugin() {
  let rootDir = process.cwd();

  const regenerate = (silent = true) => {
    try {
      generateSettingsIndex({ appRoot: rootDir, silent });
    } catch (err) {
      console.error("[settings-search-index] Failed to regenerate:", err);
    }
  };

  return {
    name: "lh-settings-search-index",
    configResolved(config: { root: string }) {
      rootDir = config.root;
    },
    buildStart() {
      regenerate(true);
    },
    configureServer(server: MinimalServer) {
      const accountDir = path.join(rootDir, "src", "modules", "account");
      regenerate(true);
      server.watcher.add(accountDir);
      const onFileEvent = (filePath: string) => {
        const normalized = path.resolve(filePath);
        if (
          normalized.startsWith(accountDir) &&
          !normalized.endsWith("settings-index.generated.json") &&
          /\.(tsx|ts|json)$/.test(normalized)
        ) {
          regenerate(true);
        }
      };
      server.watcher.on("change", onFileEvent);
      server.watcher.on("add", onFileEvent);
      server.watcher.on("unlink", onFileEvent);
    },
  };
}
