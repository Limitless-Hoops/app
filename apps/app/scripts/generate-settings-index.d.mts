export function generateSettingsIndex(options?: {
  appRoot?: string;
  silent?: boolean;
}): {
  entries: unknown[];
  outPath: string;
  changed: boolean;
};
