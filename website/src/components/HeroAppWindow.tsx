import {
  Lightbox,
  LightboxBackdrop,
  LightboxBody,
  LightboxCloseIcon,
  LightboxContent,
  LightboxImage,
  LightboxPositioner,
} from "@moduix/react/lightbox";
import {
  Activity,
  AlertTriangle,
  ArrowUpCircle,
  BarChart3,
  Bot,
  Brain,
  Code2,
  Database,
  Download,
  FileText,
  FolderGit2,
  Gauge,
  GitPullRequest,
  Globe,
  LayoutGrid,
  Maximize2,
  Moon,
  Network,
  Package,
  Plug,
  Puzzle,
  RefreshCw,
  Search,
  Server,
  Settings,
  SquareTerminal,
  Sun,
  Table2,
  Terminal,
  Trash2,
} from "lucide-react";
import { AnimatePresence, motion, useReducedMotion, useScroll, useTransform } from "motion/react";
import type { KeyboardEvent, ReactNode } from "react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { BrandLogo } from "@/components/BrandLogo";
import type { ColorScheme } from "@/lib/theme";

interface HeroAppWindowProps {
  theme: ColorScheme;
  onToggleTheme: () => void;
}

export type HeroPanelId =
  | "overview"
  | "projects-list"
  | "docker"
  | "kubernetes"
  | "databases"
  | "db-viewer"
  | "ports"
  | "api"
  | "api-traffic"
  | "servers"
  | "forge-repo"
  | "ai-agents"
  | "ai-skills"
  | "ai-mcp"
  | "ai-instructions"
  | "ai-quotas"
  | "ai-usage"
  | "ai-models"
  | "issues"
  | "updates"
  | "cleanup"
  | "setup"
  | "resources"
  | "path"
  | "packages"
  | "git"
  | "editors"
  | "cli"
  | "bun"
  | "go"
  | "node"
  | "python"
  | "rust"
  | "settings";

interface SidebarItem {
  id: HeroPanelId;
  label: string;
  section?: string;
  fullShot?: string;
  keywords: string;
  badge?: string;
  badgeTone?: "warn" | "muted" | "new";
  dot?: "ok" | "warn";
  icon: (theme: ColorScheme) => ReactNode;
}

interface SidebarSection {
  title?: string;
  items: SidebarItem[];
}

const SIDEBAR_SECTIONS: SidebarSection[] = [
  {
    items: [
      {
        id: "overview",
        label: "Overview",
        fullShot: "overview",
        keywords: "overview home dashboard summary status",
        icon: () => <LayoutGrid size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "projects-list",
        label: "Projects",
        fullShot: "projects-list",
        keywords: "projects repos folders workspaces scripts worktrees billing-api acme-web",
        badge: "4",
        badgeTone: "muted",
        icon: () => <FolderGit2 size={13.5} strokeWidth={1.9} />,
      },
    ],
  },
  {
    title: "Infrastructure",
    items: [
      {
        id: "docker",
        label: "Docker",
        fullShot: "docker",
        keywords: "docker colima containers images volumes compose",
        dot: "ok",
        icon: (theme) => <BrandLogo name="docker" alt="" theme={theme} size={13.5} />,
      },
      {
        id: "kubernetes",
        label: "Kubernetes",
        fullShot: "kubernetes",
        keywords: "kubernetes k8s kind pods deployments helm kubeconfig",
        badge: "kind-dev",
        badgeTone: "muted",
        icon: (theme) => <BrandLogo name="kubernetes" alt="" theme={theme} size={13.5} />,
      },
      {
        id: "databases",
        label: "Databases",
        fullShot: "databases",
        keywords: "databases postgres mysql redis sqlite tableplus dbeaver dev services",
        dot: "warn",
        icon: () => <Database size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "ports",
        label: "Services & Ports",
        fullShot: "ports",
        keywords: "ports tcp listeners localhost domains tunnels cloudflared",
        icon: () => <Network size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "api",
        label: "API",
        fullShot: "api",
        keywords:
          "api http rest graphql websocket sse postman bruno curl openapi traffic inspector webhooks",
        badge: "1",
        badgeTone: "muted",
        icon: () => <Globe size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "servers",
        label: "Servers",
        fullShot: "servers",
        keywords: "servers ssh vps linux remote termius systemd journalctl proxyjump tunnels",
        badge: "5",
        badgeTone: "muted",
        icon: () => <Server size={13.5} strokeWidth={1.9} />,
      },
    ],
  },
  {
    title: "AI",
    items: [
      {
        id: "ai-agents",
        label: "Agents",
        fullShot: "ai-agents",
        keywords: "ai agents claude codex cursor radar hooks",
        badge: "3",
        badgeTone: "muted",
        icon: () => <Bot size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "ai-skills",
        label: "Skills",
        fullShot: "ai-skills",
        keywords: "ai skills catalog symlinks shared",
        badge: "3",
        badgeTone: "muted",
        icon: () => <Puzzle size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "ai-mcp",
        label: "MCP",
        fullShot: "ai-mcp",
        keywords: "ai mcp model context protocol servers hearth",
        badge: "4",
        badgeTone: "muted",
        icon: () => <Plug size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "ai-instructions",
        label: "Instructions",
        keywords: "ai instructions agents.md claude.md cursorrules",
        icon: () => <FileText size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "ai-quotas",
        label: "Quotas & limits",
        fullShot: "ai-quotas",
        keywords: "ai quotas rate limits claude codex cursor copilot 18 providers",
        badge: "4",
        badgeTone: "muted",
        icon: () => <Gauge size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "ai-usage",
        label: "Usage",
        fullShot: "ai-usage",
        keywords: "ai usage spend tokens cost budget analytics",
        icon: () => <BarChart3 size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "ai-models",
        label: "Local models",
        fullShot: "ai-models",
        keywords: "ai local models ollama lm studio mlx vram gguf",
        badge: "2",
        badgeTone: "muted",
        icon: () => <Brain size={13.5} strokeWidth={1.9} />,
      },
    ],
  },
  {
    title: "Maintenance",
    items: [
      {
        id: "issues",
        label: "Issues",
        keywords: "issues problems attention warnings fix",
        badge: "3",
        badgeTone: "warn",
        icon: () => <AlertTriangle size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "updates",
        label: "Updates",
        keywords: "updates upgrade outdated versions packages",
        badge: "5",
        badgeTone: "muted",
        icon: () => <ArrowUpCircle size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "cleanup",
        label: "Cleanup",
        fullShot: "cleanup",
        keywords: "cleanup disk space cache node_modules docker prune",
        badge: "57.0 GB",
        badgeTone: "muted",
        icon: () => <Trash2 size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "setup",
        label: "Install",
        fullShot: "setup",
        keywords: "install setup new computer catalog mise brew",
        icon: () => <Download size={13.5} strokeWidth={1.9} />,
      },
    ],
  },
  {
    title: "System",
    items: [
      {
        id: "resources",
        label: "Resources",
        fullShot: "resources",
        keywords: "resources cpu memory ram swap network cores processes",
        badge: "34%",
        badgeTone: "muted",
        icon: () => <Activity size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "path",
        label: "PATH & variables",
        fullShot: "path",
        keywords: "path shell env variables zshrc startup profile",
        badge: "1",
        badgeTone: "warn",
        icon: () => <Terminal size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "packages",
        label: "Package managers",
        fullShot: "packages",
        keywords: "packages homebrew brew doctor winget scoop apt",
        icon: () => <Package size={13.5} strokeWidth={1.9} />,
      },
    ],
  },
  {
    title: "Tools",
    items: [
      {
        id: "git",
        label: "Git",
        keywords: "git ssh keys signing github gh config",
        badge: "2.48",
        badgeTone: "muted",
        icon: (theme) => <BrandLogo name="git" alt="" theme={theme} size={13.5} />,
      },
      {
        id: "editors",
        label: "Editors",
        keywords: "editors vscode cursor zed jetbrains extensions",
        badge: "3",
        badgeTone: "muted",
        icon: () => <Code2 size={13.5} strokeWidth={1.9} />,
      },
      {
        id: "cli",
        label: "CLI & clouds",
        keywords: "cli clouds aws terraform kubectl helm gh jq",
        badge: "7",
        badgeTone: "muted",
        icon: () => <SquareTerminal size={13.5} strokeWidth={1.9} />,
      },
    ],
  },
  {
    title: "Languages & runtimes",
    items: [
      {
        id: "bun",
        label: "Bun",
        keywords: "bun javascript runtime",
        badge: "1.2",
        badgeTone: "muted",
        icon: (theme) => <BrandLogo name="bun" alt="" theme={theme} size={13.5} />,
      },
      {
        id: "go",
        label: "Go",
        keywords: "go golang mise runtime",
        badge: "1.24",
        badgeTone: "muted",
        icon: (theme) => <BrandLogo name="go" alt="" theme={theme} size={13.5} />,
      },
      {
        id: "node",
        label: "Node.js",
        fullShot: "node",
        keywords: "node nodejs fnm mise nvm javascript runtime",
        badge: "22.14",
        badgeTone: "muted",
        icon: (theme) => <BrandLogo name="nodedotjs" alt="" theme={theme} size={13.5} />,
      },
      {
        id: "python",
        label: "Python",
        keywords: "python uv pyenv runtime",
        badge: "3.13",
        badgeTone: "muted",
        icon: (theme) => <BrandLogo name="python" alt="" theme={theme} size={13.5} />,
      },
      {
        id: "rust",
        label: "Rust",
        keywords: "rust rustup cargo toolchain",
        badge: "1.85",
        badgeTone: "muted",
        icon: (theme) => <BrandLogo name="rust" alt="" theme={theme} size={13.5} />,
      },
    ],
  },
];

const EXTRA_PALETTE_ITEMS: SidebarItem[] = [
  {
    id: "api-traffic",
    label: "Live HTTP & Webhook Inspector",
    section: "API",
    fullShot: "api-traffic",
    keywords: "api traffic inspector webhooks proxy mitm replay stripe",
    badge: "1.6",
    badgeTone: "new",
    icon: () => <Globe size={13.5} strokeWidth={1.9} />,
  },
  {
    id: "forge-repo",
    label: "GitHub & GitLab · acme/billing-api",
    section: "Git",
    fullShot: "forge-repo",
    keywords: "github gitlab pull requests merge requests ci pipelines jobs",
    badge: "1.6",
    badgeTone: "new",
    icon: () => <GitPullRequest size={13.5} strokeWidth={1.9} />,
  },
  {
    id: "db-viewer",
    label: "Database Viewer · billing-local.sqlite",
    section: "Databases",
    fullShot: "db-viewer",
    keywords:
      "database viewer sql tableplus dbeaver rows inspector staged diff sqlite postgres mongodb clickhouse mssql",
    icon: () => <Table2 size={13.5} strokeWidth={1.9} />,
  },
  {
    id: "settings",
    label: "Settings",
    section: "App",
    keywords: "settings theme language tray hotkey",
    icon: () => <Settings size={13.5} strokeWidth={1.9} />,
  },
];

const TOUR_PILLS: Array<{ id: HeroPanelId; label: string; badge?: string }> = [
  { id: "overview", label: "Overview" },
  { id: "api", label: "API Client", badge: "New" },
  { id: "servers", label: "SSH Servers", badge: "New" },
  { id: "db-viewer", label: "Database Viewer" },
  { id: "docker", label: "Docker & Colima" },
  { id: "kubernetes", label: "Kubernetes" },
  { id: "ai-quotas", label: "AI Quotas (18)" },
  { id: "resources", label: "System Resources" },
];

export function HeroAppWindow({ theme, onToggleTheme }: HeroAppWindowProps) {
  const [active, setActive] = useState<HeroPanelId>("overview");
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [paletteQuery, setPaletteQuery] = useState("");
  const [paletteIdx, setPaletteIdx] = useState(0);
  const [scanning, setScanning] = useState(false);
  const [checkedLabel, setCheckedLabel] = useState("Checked 2 min ago");
  const [lightboxOpen, setLightboxOpen] = useState(false);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const prefersReducedMotion = useReducedMotion();

  const { scrollYProgress } = useScroll({
    target: stageRef,
    offset: ["start end", "center center"],
  });
  const rotateX = useTransform(scrollYProgress, [0, 1], prefersReducedMotion ? [0, 0] : [5.5, 0]);
  const scale = useTransform(scrollYProgress, [0, 1], prefersReducedMotion ? [1, 1] : [0.975, 1]);

  const allItems = useMemo(() => {
    const base = SIDEBAR_SECTIONS.flatMap((sec) =>
      sec.items.map((item) => ({ ...item, section: sec.title ?? "Workspace" })),
    );
    return [...EXTRA_PALETTE_ITEMS.slice(0, 1), ...base, ...EXTRA_PALETTE_ITEMS.slice(1)];
  }, []);

  const paletteMatches = useMemo(() => {
    const q = paletteQuery.trim().toLowerCase();
    if (!q) {
      return [
        ...EXTRA_PALETTE_ITEMS.slice(0, 1),
        ...allItems.filter((i) =>
          [
            "overview",
            "docker",
            "kubernetes",
            "ai-quotas",
            "node",
            "resources",
            "packages",
          ].includes(i.id),
        ),
      ];
    }
    return allItems.filter(
      (i) => i.label.toLowerCase().includes(q) || i.keywords.toLowerCase().includes(q),
    );
  }, [allItems, paletteQuery]);

  const activeSidebarId: HeroPanelId =
    active === "db-viewer"
      ? "databases"
      : active === "api-traffic"
        ? "api"
        : active === "forge-repo"
          ? "git"
          : active;

  const activeItem = useMemo(
    () => allItems.find((i) => i.id === active) ?? allItems[0],
    [allItems, active],
  );

  const openPalette = useCallback(() => {
    setPaletteOpen(true);
    setPaletteQuery("");
    setPaletteIdx(0);
    window.setTimeout(() => searchInputRef.current?.focus(), 20);
  }, []);

  const selectPanel = useCallback((id: HeroPanelId) => {
    setActive(id);
    setPaletteOpen(false);
  }, []);

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((prev) => {
          const next = !prev;
          if (next) {
            setPaletteQuery("");
            setPaletteIdx(0);
            window.setTimeout(() => searchInputRef.current?.focus(), 20);
          }
          return next;
        });
      } else if (e.key === "Escape" && paletteOpen) {
        setPaletteOpen(false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [paletteOpen]);

  const handlePaletteKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setPaletteIdx((i) => (paletteMatches.length ? (i + 1) % paletteMatches.length : 0));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setPaletteIdx((i) =>
        paletteMatches.length ? (i - 1 + paletteMatches.length) % paletteMatches.length : 0,
      );
    } else if (e.key === "Enter" && paletteMatches[paletteIdx]) {
      e.preventDefault();
      selectPanel(paletteMatches[paletteIdx].id);
    } else if (e.key === "Escape") {
      e.preventDefault();
      setPaletteOpen(false);
    }
  };

  const handleRescan = () => {
    if (scanning) return;
    setScanning(true);
    setCheckedLabel("Checking...");
    window.setTimeout(() => {
      setScanning(false);
      setCheckedLabel("Checked just now");
    }, 850);
  };

  const activeLabel = activeItem?.label ?? "Overview";
  const panelSrc = `/screenshots/panels/${active}-${theme}.webp`;
  const fullSrc = `/screenshots/${activeItem?.fullShot ?? `panels/${active}`}-${theme}.webp`;

  return (
    <div className="hero-demo-root">
      {/* Guided Tour Pill Bar */}
      <div className="hero-tour-bar" role="tablist" aria-label="Interactive Hearth demo screens">
        {TOUR_PILLS.map((pill) => {
          const isActive = active === pill.id;
          return (
            <button
              key={pill.id}
              type="button"
              role="tab"
              aria-selected={isActive}
              className="hero-tour-pill"
              data-active={isActive}
              onClick={() => selectPanel(pill.id)}
            >
              {isActive ? (
                <motion.span
                  layoutId="hero-tour-pill-bg"
                  className="hero-tour-pill-bg"
                  transition={{ type: "spring", stiffness: 460, damping: 34 }}
                />
              ) : null}
              <span className="hero-tour-pill-label">{pill.label}</span>
              {pill.badge ? <span className="hero-tour-badge">{pill.badge}</span> : null}
            </button>
          );
        })}
      </div>

      {/* 3D Scroll-Driven App Window Frame */}
      <div ref={stageRef} className="hero-window-stage">
        <motion.div
          className="hero-app-shell"
          data-theme={theme}
          style={{ rotateX, scale, transformOrigin: "center top" }}
          aria-label="Interactive Hearth 1.5 desktop application preview"
        >
          {/* Floating Island Sidebar matching 1.5 */}
          <div className="ha-sidebar-wrap">
            <aside className="ha-sidebar">
              <div className="ha-traffic-lights" aria-hidden="true">
                <span className="ha-tl ha-tl-red" />
                <span className="ha-tl ha-tl-yellow" />
                <span className="ha-tl ha-tl-green" />
              </div>

              <div className="ha-brand">
                <img
                  src="/app-icon.png"
                  alt=""
                  width={24}
                  height={24}
                  className="ha-brand-icon"
                  aria-hidden="true"
                />
                <div className="ha-brand-text">
                  <strong>Hearth</strong>
                  <span>alex-macbook</span>
                </div>
              </div>

              <button
                type="button"
                className="ha-search-btn"
                onClick={openPalette}
                aria-label="Open Command Palette"
              >
                <Search size={12} aria-hidden="true" />
                <span className="ha-search-label">Find a tool...</span>
                <kbd className="ha-search-kbd">⌘K</kbd>
              </button>

              <nav className="ha-nav" aria-label="Hearth sidebar preview">
                {SIDEBAR_SECTIONS.map((section, idx) => (
                  <div key={section.title ?? `top-${idx}`}>
                    {section.title ? <div className="ha-section-title">{section.title}</div> : null}
                    {section.items.map((item) => {
                      const isActive = activeSidebarId === item.id;
                      return (
                        <button
                          key={item.id}
                          type="button"
                          className="ha-item"
                          data-active={isActive}
                          aria-current={isActive ? "page" : undefined}
                          onClick={() => selectPanel(item.id)}
                        >
                          {isActive ? (
                            <motion.span
                              layoutId="ha-sidebar-pill"
                              className="ha-item-pill"
                              transition={{ type: "spring", stiffness: 520, damping: 38 }}
                            />
                          ) : null}
                          <span className="ha-item-ico" aria-hidden="true">
                            {item.icon(theme)}
                          </span>
                          <span className="ha-item-label">{item.label}</span>
                          {item.badge ? (
                            <span className="ha-item-badge" data-tone={item.badgeTone ?? "muted"}>
                              {item.badge}
                            </span>
                          ) : null}
                          {item.dot ? (
                            <span className="ha-item-dot" data-tone={item.dot} aria-hidden="true" />
                          ) : null}
                        </button>
                      );
                    })}
                  </div>
                ))}
              </nav>

              <div className="ha-footer">
                <button
                  type="button"
                  className="ha-item"
                  data-active={active === "settings"}
                  onClick={() => selectPanel("settings")}
                >
                  {active === "settings" ? (
                    <motion.span
                      layoutId="ha-sidebar-pill"
                      className="ha-item-pill"
                      transition={{ type: "spring", stiffness: 520, damping: 38 }}
                    />
                  ) : null}
                  <span className="ha-item-ico" aria-hidden="true">
                    <Settings size={13.5} strokeWidth={1.9} />
                  </span>
                  <span className="ha-item-label">Settings</span>
                </button>

                <div className="ha-status-row">
                  <span className="ha-status-text">
                    <span className="ha-status-dot" data-scanning={scanning} aria-hidden="true" />
                    <span>{checkedLabel}</span>
                  </span>

                  <button
                    type="button"
                    className="ha-icon-btn"
                    onClick={onToggleTheme}
                    aria-label="Toggle theme"
                    title="Toggle light / dark theme"
                  >
                    {theme === "dark" ? <Sun size={12} /> : <Moon size={12} />}
                  </button>

                  <button
                    type="button"
                    className="ha-icon-btn"
                    onClick={handleRescan}
                    aria-label="Rescan environment"
                    title="Rescan environment"
                  >
                    <RefreshCw size={11.5} className={scanning ? "ha-spin" : undefined} />
                  </button>
                </div>
              </div>
            </aside>
          </div>

          {/* Right Main Stage */}
          <div className="ha-stage">
            <AnimatePresence mode="wait" initial={false}>
              <motion.img
                key={`${active}-${theme}`}
                src={panelSrc}
                alt={`Hearth 1.5 ${activeLabel} screen`}
                className="ha-panel-img"
                width={2064}
                height={1640}
                decoding="async"
                initial={prefersReducedMotion ? false : { opacity: 0.45 }}
                animate={{ opacity: 1 }}
                exit={prefersReducedMotion ? undefined : { opacity: 0.45 }}
                transition={{ duration: 0.14 }}
              />
            </AnimatePresence>

            <div className="ha-stage-actions">
              {active === "databases" ? (
                <button
                  type="button"
                  className="ha-stage-chip"
                  onClick={() => selectPanel("db-viewer")}
                >
                  <Table2 size={12} aria-hidden="true" />
                  <span>Open SQL Viewer</span>
                </button>
              ) : null}
              <button type="button" className="ha-stage-chip" onClick={() => setLightboxOpen(true)}>
                <Maximize2 size={12} aria-hidden="true" />
                <span>Inspect full screen</span>
              </button>
            </div>
          </div>

          {/* In-Window Command Palette (⌘K) */}
          <AnimatePresence>
            {paletteOpen ? (
              <motion.div
                className="ha-palette-backdrop"
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                exit={{ opacity: 0 }}
                transition={{ duration: 0.14 }}
                onClick={() => setPaletteOpen(false)}
              >
                <motion.div
                  className="ha-palette"
                  initial={{ opacity: 0, scale: 0.96, y: -8 }}
                  animate={{ opacity: 1, scale: 1, y: 0 }}
                  exit={{ opacity: 0, scale: 0.96, y: -8 }}
                  transition={{ duration: 0.16 }}
                  onClick={(e) => e.stopPropagation()}
                  role="dialog"
                  aria-label="Hearth Command Palette"
                >
                  <div className="ha-palette-head">
                    <Search size={14} style={{ color: "var(--ha-text-faint)" }} />
                    <input
                      ref={searchInputRef}
                      type="text"
                      value={paletteQuery}
                      onChange={(e) => {
                        setPaletteQuery(e.target.value);
                        setPaletteIdx(0);
                      }}
                      onKeyDown={handlePaletteKeyDown}
                      placeholder="Jump to Database Viewer, Docker, AI Quotas, mise..."
                    />
                    <kbd className="ha-search-kbd">ESC</kbd>
                  </div>

                  <div className="ha-palette-list">
                    {paletteMatches.length === 0 ? (
                      <div
                        style={{
                          padding: "16px 12px",
                          fontSize: "12px",
                          color: "var(--ha-text-faint)",
                        }}
                      >
                        No matching screen in demo
                      </div>
                    ) : (
                      paletteMatches.slice(0, 9).map((item, idx) => (
                        <button
                          key={item.id}
                          type="button"
                          className="ha-palette-row"
                          data-selected={idx === paletteIdx}
                          onMouseEnter={() => setPaletteIdx(idx)}
                          onClick={() => selectPanel(item.id)}
                        >
                          <span className="ha-item-ico" aria-hidden="true">
                            {item.icon(theme)}
                          </span>
                          <span>{item.label}</span>
                          <span className="ha-palette-row-meta">{item.section}</span>
                        </button>
                      ))
                    )}
                  </div>

                  <div className="ha-palette-foot">
                    <span>↑↓ navigate · ↵ open screen</span>
                    <span className="mono">⌘K</span>
                  </div>
                </motion.div>
              </motion.div>
            ) : null}
          </AnimatePresence>
        </motion.div>
      </div>

      {/* Fullscreen Retina Lightbox */}
      <Lightbox open={lightboxOpen} onOpenChange={(details) => setLightboxOpen(details.open)}>
        <LightboxBackdrop />
        <LightboxPositioner>
          <LightboxContent className="hearth-lightbox">
            <LightboxCloseIcon />
            <LightboxBody>
              <LightboxImage
                src={fullSrc}
                alt={`Full Hearth 1.5 ${activeLabel} screenshot`}
                width={2240}
                height={1435}
                closeOnClick
              />
            </LightboxBody>
          </LightboxContent>
        </LightboxPositioner>
      </Lightbox>
    </div>
  );
}
