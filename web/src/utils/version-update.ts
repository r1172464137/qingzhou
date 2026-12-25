export type UpdateReleaseChannel = "stable" | "dev";

// Development and review builds are opt-in downloads.
export const getUpdateReleaseChannel = (): UpdateReleaseChannel => "stable";

export function formatVersion(version: string) {
  const tag = version.trim().replace(/^v/i, "");

  if (/^beta$/i.test(tag)) return "测试版";
  if (/^dev$/i.test(tag)) return "开发版";

  return /^\d/.test(tag) ? `v${tag}` : version;
}
