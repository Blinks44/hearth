import fs from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import sharp from 'sharp'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const repoRoot = path.resolve(root, '..')
const promoDir = path.join(repoRoot, '.local', 'promo')
const promoPanelsDir = path.join(promoDir, 'panels')
const publicDir = path.join(root, 'public')
const screenshotsDir = path.join(publicDir, 'screenshots')
const panelsDir = path.join(screenshotsDir, 'panels')
const docsScreenshotsDir = path.join(repoRoot, 'docs', 'screenshots')
const logosDir = path.join(publicDir, 'logos')
const resourcesLogoDir = path.join(repoRoot, 'resources', 'icons', 'logo')

const LOGOS = [
  'nodedotjs.svg',
  'python.svg',
  'go.svg',
  'rust.svg',
  'rust-dark.svg',
  'bun.svg',
  'docker.svg',
  'kubernetes.svg',
  'postgresql.svg',
  'claude.svg',
  'openai.svg',
  'openai-dark.svg',
  'cursor.svg',
  'cursor-dark.svg',
  'githubcopilot.svg',
  'githubcopilot-dark.svg',
  'git.svg',
  'redis.svg',
  'mysql.svg',
  'mysql-dark.svg',
  'nginx.svg',
  'pnpm.svg',
  'pnpm-dark.svg',
  'mongodb.svg',
  'clickhouse.svg',
  'clickhouse-dark.svg',
  'elasticsearch.svg',
  'elasticsearch-dark.svg',
  'github.svg',
  'github-dark.svg',
  'gitlab.svg',
]

const SCREENSHOTS = [
  'overview-light',
  'overview-dark',
  'projects-light',
  'projects-dark',
  'projects-list-light',
  'projects-list-dark',
  'plan-diff-light',
  'plan-diff-dark',
  'docker-light',
  'docker-dark',
  'kubernetes-light',
  'kubernetes-dark',
  'databases-light',
  'databases-dark',
  'db-viewer-light',
  'db-viewer-dark',
  'node-light',
  'node-dark',
  'path-light',
  'path-dark',
  'packages-light',
  'packages-dark',
  'ai-agents-light',
  'ai-agents-dark',
  'ai-skills-light',
  'ai-skills-dark',
  'ai-quotas-light',
  'ai-quotas-dark',
  'ai-usage-light',
  'ai-usage-dark',
  'ai-mcp-light',
  'ai-mcp-dark',
  'ai-models-light',
  'ai-models-dark',
  'resources-light',
  'resources-dark',
  'ports-light',
  'ports-dark',
  'api-light',
  'api-dark',
  'api-traffic-light',
  'api-traffic-dark',
  'servers-light',
  'servers-dark',
  'forge-repo-light',
  'forge-repo-dark',
  'cleanup-light',
  'cleanup-dark',
  'setup-light',
  'setup-dark',
  'new-project-light',
  'new-project-dark',
]

const TRAY_SHOTS = ['tray-popover-light', 'tray-popover-dark']

const README_FRAMED = [
  'overview-light',
  'overview-dark',
  'new-project-light',
  'new-project-dark',
  'db-viewer-light',
  'db-viewer-dark',
  'api-light',
  'api-dark',
  'api-traffic-light',
  'api-traffic-dark',
  'servers-light',
  'servers-dark',
  'forge-repo-light',
  'forge-repo-dark',
  'cleanup-light',
  'cleanup-dark',
  'docker-light',
  'docker-dark',
  'kubernetes-light',
  'kubernetes-dark',
  'ai-quotas-light',
  'ai-quotas-dark',
  'ai-mcp-light',
  'ai-mcp-dark',
  'resources-light',
  'resources-dark',
  'plan-diff-light',
  'plan-diff-dark',
]

async function writeFramedScreenshot(src, dest, isDark) {
  const innerWidth = 2240
  const resized = await sharp(src)
    .resize({ width: innerWidth, withoutEnlargement: true })
    .ensureAlpha()
    .png()
    .toBuffer({ resolveWithObject: true })

  const w = resized.info.width
  const h = resized.info.height
  const padX = 56
  const padTop = 36
  const padBottom = 72
  const canvasW = w + padX * 2
  const canvasH = h + padTop + padBottom
  const radius = 22

  const maskSvg = Buffer.from(
    `<svg width="${w}" height="${h}" xmlns="http://www.w3.org/2000/svg">` +
      `<rect x="0" y="0" width="${w}" height="${h}" rx="${radius}" ry="${radius}" fill="#fff"/>` +
      `</svg>`,
  )

  const rounded = await sharp(resized.data)
    .composite([{ input: maskSvg, blend: 'dest-in' }])
    .png()
    .toBuffer()

  const shadowOpacity = isDark ? 0.42 : 0.2
  const stroke = isDark ? 'rgba(255,255,255,0.12)' : 'rgba(18,16,14,0.12)'

  const shadowSvg = Buffer.from(
    `<svg width="${canvasW}" height="${canvasH}" xmlns="http://www.w3.org/2000/svg">` +
      `<defs>` +
      `<filter id="s" x="-20%" y="-20%" width="140%" height="140%">` +
      `<feDropShadow dx="0" dy="18" stdDeviation="18" flood-color="#000" flood-opacity="${shadowOpacity}"/>` +
      `</filter>` +
      `</defs>` +
      `<rect x="${padX}" y="${padTop}" width="${w}" height="${h}" rx="${radius}" ry="${radius}" fill="#000" filter="url(#s)"/>` +
      `</svg>`,
  )

  const borderSvg = Buffer.from(
    `<svg width="${canvasW}" height="${canvasH}" xmlns="http://www.w3.org/2000/svg">` +
      `<rect x="${padX + 0.5}" y="${padTop + 0.5}" width="${w - 1}" height="${h - 1}" rx="${radius}" ry="${radius}" fill="none" stroke="${stroke}" stroke-width="1"/>` +
      `</svg>`,
  )

  await sharp({
    create: {
      width: canvasW,
      height: canvasH,
      channels: 4,
      background: { r: 0, g: 0, b: 0, alpha: 0 },
    },
  })
    .composite([
      { input: shadowSvg, top: 0, left: 0 },
      { input: rounded, top: padTop, left: padX },
      { input: borderSvg, top: 0, left: 0 },
    ])
    .webp({ quality: 88, effort: 5 })
    .toFile(dest)
}

await fs.mkdir(screenshotsDir, { recursive: true })
await fs.mkdir(panelsDir, { recursive: true })
await fs.mkdir(docsScreenshotsDir, { recursive: true })
await fs.mkdir(logosDir, { recursive: true })

// App icon (192x192 PNG for crisp favicon & navbar mark)
const appIconSrc = path.join(repoRoot, 'resources', 'icon.png')
await sharp(appIconSrc)
  .resize(192, 192)
  .png({ compressionLevel: 9 })
  .toFile(path.join(publicDir, 'app-icon.png'))
console.log('Synced app-icon.png (192x192)')

// Copy brand logos
for (const file of LOGOS) {
  await fs.copyFile(path.join(resourcesLogoDir, file), path.join(logosDir, file))
}
console.log(`Copied ${LOGOS.length} brand SVGs to public/logos/`)

// Convert Retina promo screenshots (.local/promo/*.png) to optimized WebP
let converted = 0
for (const name of SCREENSHOTS) {
  const src = path.join(promoDir, `${name}.png`)
  try {
    await fs.access(src)
  } catch {
    console.warn(`Skipping missing screenshot: ${src}`)
    continue
  }
  const dest = path.join(screenshotsDir, `${name}.webp`)
  await sharp(src)
    .resize({ width: 2240, withoutEnlargement: true })
    .webp({ quality: 88, effort: 5 })
    .toFile(dest)
  const stat = await fs.stat(dest)
  converted++
  console.log(`Converted ${name}.webp (${Math.round(stat.size / 1024)} KB)`)
}

// Convert trimmed standalone tray popover screenshots (alpha-preserving WebP)
for (const name of TRAY_SHOTS) {
  const src = path.join(promoDir, `${name}.png`)
  try {
    await fs.access(src)
  } catch {
    console.warn(`Skipping missing tray screenshot: ${src}`)
    continue
  }
  const dest = path.join(screenshotsDir, `${name}.webp`)
  await sharp(src).trim().webp({ quality: 90, effort: 5 }).toFile(dest)
  const stat = await fs.stat(dest)
  console.log(`Converted ${name}.webp (${Math.round(stat.size / 1024)} KB)`)
}

// Convert all cropped sidebar panels (.local/promo/panels/*.png) to WebP
let panelsConverted = 0
try {
  const entries = await fs.readdir(promoPanelsDir)
  for (const entry of entries.sort()) {
    if (!entry.endsWith('.png')) continue
    const base = entry.slice(0, -4)
    const src = path.join(promoPanelsDir, entry)
    const dest = path.join(panelsDir, `${base}.webp`)
    await sharp(src).webp({ quality: 88, effort: 5 }).toFile(dest)
    panelsConverted++
  }
} catch (err) {
  console.warn(`Skipping panels directory: ${err.message}`)
}
console.log(`Converted ${panelsConverted} panel WebPs to public/screenshots/panels/`)

// Generate framed README screenshots in docs/screenshots/
let framedConverted = 0
for (const name of README_FRAMED) {
  const src = path.join(promoDir, `${name}.png`)
  try {
    await fs.access(src)
  } catch {
    console.warn(`Skipping missing README screenshot: ${src}`)
    continue
  }
  const dest = path.join(docsScreenshotsDir, `${name}.webp`)
  await writeFramedScreenshot(src, dest, name.endsWith('-dark'))
  const stat = await fs.stat(dest)
  framedConverted++
  console.log(`Framed docs/screenshots/${name}.webp (${Math.round(stat.size / 1024)} KB)`)
}

console.log(
  `Done: ${converted}/${SCREENSHOTS.length} full, ${panelsConverted} panels, ${framedConverted}/${README_FRAMED.length} framed README screenshots.`,
)
