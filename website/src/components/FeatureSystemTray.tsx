import { Check, Code2, GitBranch, Globe, Smartphone, SquareTerminal } from "lucide-react";
import { useState } from "react";
import * as m from "@/integrations/i18n/paraglide/messages";
import type { ColorScheme } from "@/lib/theme";

interface FeatureSystemTrayProps {
  theme: ColorScheme;
}

const CLEANUP_ITEMS = [
  { id: "nm", gb: 11.2, label: "Stale node_modules (180d+)" },
  { id: "pnpm", gb: 6.4, label: "pnpm store & uv caches" },
  { id: "docker", gb: 5.5, label: "Docker images & build cache" },
  { id: "xcode", gb: 14.8, label: "Xcode DerivedData & Simulators" },
] as const;

export function FeatureSystemTray({ theme }: FeatureSystemTrayProps) {
  const [checked, setChecked] = useState<Record<string, boolean>>({
    nm: true,
    pnpm: true,
    docker: true,
    xcode: false,
  });

  const selectedGb = CLEANUP_ITEMS.reduce((sum, item) => sum + (checked[item.id] ? item.gb : 0), 0);

  const toggle = (id: string) => {
    setChecked((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const extraTiles = [
    { icon: GitBranch, title: m.extraGitTitle(), desc: m.extraGitDesc() },
    { icon: Code2, title: m.extraEditorsTitle(), desc: m.extraEditorsDesc() },
    { icon: SquareTerminal, title: m.extraCliTitle(), desc: m.extraCliDesc() },
    { icon: Smartphone, title: m.extraMobileTitle(), desc: m.extraMobileDesc() },
    { icon: Globe, title: m.extraDomainsTitle(), desc: m.extraDomainsDesc() },
  ];

  return (
    <section id="feature-system" className="feature-band" data-reveal>
      <div className="container">
        <div className="section-header">
          <span className="eyebrow-label">{m.featSysEyebrow()}</span>
          <h2 className="section-title">{m.featSysTitle()}</h2>
          <p className="section-subtitle">{m.featSysSubtitle()}</p>
        </div>

        <div className="sys-bento-grid">
          {/* Card 1: Tall / Prominent Live Menu Bar Tray Control Center */}
          <article className="sys-card sys-card-tray">
            <div className="sys-card-copy">
              <span className="pill pill-accent">{m.featSysTrayPill()}</span>
              <h3>{m.featSysTrayTitle()}</h3>
              <p>{m.featSysTrayDesc()}</p>
            </div>
            <div className="tray-stage">
              <div className="tray-menubar-strip" aria-hidden="true">
                <span className="mono">Hearth</span>
                <span className="tray-menubar-right mono">CPU 34% · 14.6 GB · 09:42</span>
              </div>
              <img
                src={`/screenshots/tray-popover-${theme}.webp`}
                alt="Hearth native menu bar control center popover"
                className="tray-popover-img"
                width={760}
                height={1020}
                loading="lazy"
                decoding="async"
              />
            </div>
          </article>

          {/* Card 2: Interactive Smart Disk Cleanup */}
          <article className="sys-card">
            <div className="sys-card-copy">
              <span className="pill pill-warning">{m.bentoCleanupPill()}</span>
              <h3>{m.bentoCleanupTitle()}</h3>
              <p>{m.bentoCleanupDesc()}</p>
            </div>

            <div className="sys-cleanup-box">
              {CLEANUP_ITEMS.map((item) => {
                const on = Boolean(checked[item.id]);
                return (
                  <button
                    key={item.id}
                    type="button"
                    className="sys-cleanup-row"
                    data-checked={on}
                    onClick={() => toggle(item.id)}
                  >
                    <span className="cleanup-check" data-checked={on} aria-hidden="true">
                      {on ? <Check size={11} strokeWidth={3} /> : null}
                    </span>
                    <span className="sys-cleanup-label">{item.label}</span>
                    <span className="mono sys-cleanup-gb">{item.gb.toFixed(1)} GB</span>
                  </button>
                );
              })}
              <div className="sys-cleanup-total">
                <span>{m.featSysCleanupReady()}</span>
                <strong className="mono">{selectedGb.toFixed(1)} GB</strong>
              </div>
            </div>
          </article>

          {/* Card 3: System Resources & Apple Silicon P/E Cores */}
          <article className="sys-card">
            <div className="sys-card-copy">
              <span className="pill pill-success">{m.featSysResPill()}</span>
              <h3>{m.featSysResTitle()}</h3>
              <p>{m.featSysResDesc()}</p>
            </div>

            <div className="sys-shot-frame">
              <img
                src={`/screenshots/resources-${theme}.webp`}
                alt="Hearth System Resources monitor with P/E cores, memory pressure, and dev-stack RAM attribution"
                className="sys-shot-img"
                width={2240}
                height={1435}
                loading="lazy"
                decoding="async"
              />
            </div>
          </article>
        </div>

        {/* Compact "And everything else on your machine" strip */}
        <div className="extras-strip">
          <div className="extras-head">
            <span className="eyebrow-label">{m.extrasEyebrow()}</span>
            <h3>{m.extrasTitle()}</h3>
          </div>
          <div className="extras-grid">
            {extraTiles.map((tile) => {
              const Icon = tile.icon;
              return (
                <div key={tile.title} className="extra-tile">
                  <span className="extra-tile-ico" aria-hidden="true">
                    <Icon size={16} strokeWidth={1.9} />
                  </span>
                  <strong>{tile.title}</strong>
                  <p>{tile.desc}</p>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </section>
  );
}
