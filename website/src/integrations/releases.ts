import { createServerFn } from "@tanstack/react-start";
import { site } from "@/config/site";

export interface ReleaseAssets {
  version: string;
  tag: string;
  releaseUrl: string;
  checksumsUrl: string;
  macosArm64: string;
  macosAmd64: string;
  windowsAmd64: string;
  windowsArm64: string;
  linuxDebAmd64: string;
  linuxDebArm64: string;
  linuxRpmAmd64: string;
  linuxRpmArm64: string;
  linuxTarAmd64: string;
  linuxTarArm64: string;
  isFallback: boolean;
}

interface GitHubReleaseAsset {
  name?: string;
  browser_download_url?: string;
}

interface GitHubReleasePayload {
  tag_name?: string;
  html_url?: string;
  assets?: GitHubReleaseAsset[];
}

const CACHE_TTL_MS = 15 * 60 * 1000;
const FETCH_TIMEOUT_MS = 3500;

let cached: { value: ReleaseAssets; expiresAt: number } | null = null;

export function fallbackReleaseAssets(): ReleaseAssets {
  const url = site.latestRelease;
  return {
    version: site.defaultVersion,
    tag: `v${site.defaultVersion}`,
    releaseUrl: url,
    checksumsUrl: url,
    macosArm64: url,
    macosAmd64: url,
    windowsAmd64: url,
    windowsArm64: url,
    linuxDebAmd64: url,
    linuxDebArm64: url,
    linuxRpmAmd64: url,
    linuxRpmArm64: url,
    linuxTarAmd64: url,
    linuxTarArm64: url,
    isFallback: true,
  };
}

export function parseGitHubRelease(payload: GitHubReleasePayload): ReleaseAssets {
  const rawTag = payload.tag_name?.trim() || `v${site.defaultVersion}`;
  const version = rawTag.replace(/^v/i, "") || site.defaultVersion;
  const releaseUrl = payload.html_url?.trim() || site.latestRelease;
  const assets = Array.isArray(payload.assets) ? payload.assets : [];

  const findAsset = (predicate: (name: string) => boolean, fallback = releaseUrl): string => {
    const match = assets.find(
      (item) => item.name && item.browser_download_url && predicate(item.name.toLowerCase()),
    );
    return match?.browser_download_url ?? fallback;
  };

  const legacyMacDmg = findAsset((name) => name.endsWith(".dmg"));

  return {
    version,
    tag: rawTag,
    releaseUrl,
    checksumsUrl: findAsset((name) => name === "sha256sums.txt" || name === "sha256sums"),
    macosArm64: findAsset((name) => name.endsWith(".dmg") && name.includes("arm64"), legacyMacDmg),
    macosAmd64: findAsset(
      (name) => name.endsWith(".dmg") && (name.includes("amd64") || name.includes("x64")),
      legacyMacDmg,
    ),
    windowsAmd64: findAsset(
      (name) => name.endsWith(".exe") && (name.includes("amd64") || name.includes("x64")),
    ),
    windowsArm64: findAsset((name) => name.endsWith(".exe") && name.includes("arm64")),
    linuxDebAmd64: findAsset(
      (name) => name.endsWith(".deb") && (name.includes("amd64") || name.includes("x86_64")),
    ),
    linuxDebArm64: findAsset((name) => name.endsWith(".deb") && name.includes("arm64")),
    linuxRpmAmd64: findAsset(
      (name) => name.endsWith(".rpm") && (name.includes("x86_64") || name.includes("amd64")),
    ),
    linuxRpmArm64: findAsset(
      (name) => name.endsWith(".rpm") && (name.includes("aarch64") || name.includes("arm64")),
    ),
    linuxTarAmd64: findAsset(
      (name) =>
        name.includes("linux") &&
        name.endsWith(".tar.gz") &&
        (name.includes("amd64") || name.includes("x86_64")),
    ),
    linuxTarArm64: findAsset(
      (name) => name.includes("linux") && name.endsWith(".tar.gz") && name.includes("arm64"),
    ),
    isFallback: false,
  };
}

export function extractTagFromLocation(location: string | null | undefined): string | null {
  if (!location) {
    return null;
  }
  const match = location.match(/\/releases\/tag\/([^/?#]+)/);
  if (!match?.[1]) {
    return null;
  }
  try {
    return decodeURIComponent(match[1]);
  } catch {
    return match[1];
  }
}

export function releaseAssetsForTag(rawTag: string): ReleaseAssets {
  const tag = rawTag.trim();
  const version = tag.replace(/^v/i, "") || site.defaultVersion;
  const normalizedTag = tag || `v${version}`;
  const encodedTag = encodeURIComponent(normalizedTag);
  const base = `${site.releases}/download/${encodedTag}`;
  const hasSplitMacDmg = !version.startsWith("1.0.");

  return {
    version,
    tag: normalizedTag,
    releaseUrl: `${site.releases}/tag/${encodedTag}`,
    checksumsUrl: `${base}/SHA256SUMS.txt`,
    macosArm64: hasSplitMacDmg
      ? `${base}/hearth-${version}-arm64.dmg`
      : `${base}/hearth-${version}.dmg`,
    macosAmd64: hasSplitMacDmg
      ? `${base}/hearth-${version}-amd64.dmg`
      : `${base}/hearth-${version}.dmg`,
    windowsAmd64: `${base}/hearth-setup-${version}-amd64.exe`,
    windowsArm64: `${base}/hearth-setup-${version}-arm64.exe`,
    linuxDebAmd64: `${base}/hearth_${version}_amd64.deb`,
    linuxDebArm64: `${base}/hearth_${version}_arm64.deb`,
    linuxRpmAmd64: `${base}/hearth-${version}-1.x86_64.rpm`,
    linuxRpmArm64: `${base}/hearth-${version}-1.aarch64.rpm`,
    linuxTarAmd64: `${base}/hearth-${version}-linux-amd64.tar.gz`,
    linuxTarArm64: `${base}/hearth-${version}-linux-arm64.tar.gz`,
    isFallback: false,
  };
}

export async function fetchLatestRelease(
  fetcher: typeof fetch = fetch,
  now = Date.now(),
): Promise<ReleaseAssets> {
  if (cached && now < cached.expiresAt) {
    return cached.value;
  }

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), FETCH_TIMEOUT_MS);

  try {
    // Prefer the unthrottled /releases/latest redirect so shared Cloudflare
    // Workers egress IPs never trip api.github.com's 60 req/hr limit.
    const redirectResponse = await fetcher(site.latestRelease, {
      method: "HEAD",
      redirect: "manual",
      headers: {
        "User-Agent": "hearth-website",
      },
      signal: controller.signal,
    });
    const redirectedTag =
      extractTagFromLocation(redirectResponse.headers.get("location")) ??
      extractTagFromLocation(redirectResponse.url);
    if (redirectedTag) {
      const resolved = releaseAssetsForTag(redirectedTag);
      cached = { value: resolved, expiresAt: now + CACHE_TTL_MS };
      return resolved;
    }

    const response = await fetcher(
      `https://api.github.com/repos/${site.repoOwner}/${site.repoName}/releases/latest`,
      {
        headers: {
          Accept: "application/vnd.github+json",
          "User-Agent": "hearth-website",
        },
        signal: controller.signal,
      },
    );
    if (!response.ok) {
      const fallback = fallbackReleaseAssets();
      cached = { value: fallback, expiresAt: now + 5 * 60 * 1000 };
      return fallback;
    }
    const payload = (await response.json()) as GitHubReleasePayload;
    const parsed = parseGitHubRelease(payload);
    cached = { value: parsed, expiresAt: now + CACHE_TTL_MS };
    return parsed;
  } catch {
    const fallback = fallbackReleaseAssets();
    cached = { value: fallback, expiresAt: now + 2 * 60 * 1000 };
    return fallback;
  } finally {
    clearTimeout(timer);
  }
}

export function resetReleaseCache(): void {
  cached = null;
}

export const getLatestRelease = createServerFn({ method: "GET" }).handler(async () => {
  return fetchLatestRelease();
});
