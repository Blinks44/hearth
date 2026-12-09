import { Check, Terminal } from "lucide-react";
import { motion } from "motion/react";
import { useState } from "react";
import { FeatureScreenShowcase } from "@/components/FeatureScreenShowcase";
import * as m from "@/integrations/i18n/paraglide/messages";
import type { ColorScheme } from "@/lib/theme";

interface FeatureRuntimesProps {
  theme: ColorScheme;
}

const BEFORE_WATERFALL = [
  { label: "nvm.sh (eager load)", ms: 460, pct: 55, tone: "danger" as const },
  { label: "pyenv init --path", ms: 210, pct: 25, tone: "warn" as const },
  { label: "brew shellenv + compinit", ms: 120, pct: 14, tone: "muted" as const },
  { label: "stale ~/.nvm PATH entry", ms: 50, pct: 6, tone: "warn" as const },
];

const AFTER_WATERFALL = [
  { label: "mise activate zsh", ms: 38, pct: 40, tone: "ok" as const },
  { label: "pyenv init --no-rehash", ms: 24, pct: 25, tone: "ok" as const },
  { label: "brew shellenv (cached)", ms: 22, pct: 23, tone: "ok" as const },
  { label: "clean PATH (0 duplicates)", ms: 11, pct: 12, tone: "ok" as const },
];

export function FeatureRuntimes({ theme }: FeatureRuntimesProps) {
  const [optimized, setOptimized] = useState(false);
  const rows = optimized ? AFTER_WATERFALL : BEFORE_WATERFALL;
  const totalMs = optimized ? 95 : 840;

  return (
    <section id="feature-runtimes" className="feature-band" data-reveal>
      <div className="container">
        <div className="feature-split">
          <div className="feature-copy">
            <span className="pill pill-accent">{m.featRuntimesPill()}</span>
            <h2 className="feature-title">{m.featRuntimesTitle()}</h2>
            <p className="feature-desc">{m.featRuntimesDesc()}</p>

            <ul className="feature-bullets">
              {[m.featRuntimesB1(), m.featRuntimesB2(), m.featRuntimesB3()].map((bullet) => (
                <li key={bullet}>
                  <span className="check-dot" aria-hidden="true">
                    <Check size={12} strokeWidth={2.8} />
                  </span>
                  <span>{bullet}</span>
                </li>
              ))}
            </ul>

            {/* Interactive Shell Startup Waterfall */}
            <div className="interactive-mini-card">
              <div className="mini-card-head">
                <div className="mini-card-title">
                  <Terminal size={14} aria-hidden="true" />
                  <span>{m.featRuntimesWidgetTitle()}</span>
                </div>
                <div className="mini-toggle" role="group" aria-label="Shell startup comparison">
                  <button
                    type="button"
                    className="mini-toggle-btn"
                    data-active={!optimized}
                    onClick={() => setOptimized(false)}
                  >
                    {m.featRuntimesBefore()} · 840 ms
                  </button>
                  <button
                    type="button"
                    className="mini-toggle-btn"
                    data-active={optimized}
                    onClick={() => setOptimized(true)}
                  >
                    {m.featRuntimesAfter()} · 95 ms
                  </button>
                </div>
              </div>

              <div className="waterfall-list">
                {rows.map((row) => (
                  <div key={row.label} className="waterfall-row">
                    <div className="waterfall-row-head">
                      <span className="mono">{row.label}</span>
                      <span className="mono waterfall-ms" data-tone={row.tone}>
                        {row.ms} ms
                      </span>
                    </div>
                    <div className="waterfall-track">
                      <motion.div
                        className="waterfall-fill"
                        data-tone={row.tone}
                        initial={false}
                        animate={{ width: `${optimized ? Math.max(8, row.pct * 0.25) : row.pct}%` }}
                        transition={{ type: "spring", stiffness: 260, damping: 28 }}
                      />
                    </div>
                  </div>
                ))}
              </div>

              <div className="mini-card-foot">
                <span className="mono">
                  {m.featRuntimesTotalLabel()}:{" "}
                  <strong
                    style={{ color: optimized ? "var(--hearth-success)" : "var(--hearth-danger)" }}
                  >
                    {totalMs} ms
                  </strong>
                </span>
                <button
                  type="button"
                  className="mini-action-link"
                  onClick={() => setOptimized((v) => !v)}
                >
                  {optimized ? m.featRuntimesResetBtn() : m.featRuntimesFixBtn()}
                </button>
              </div>
            </div>
          </div>

          <div className="feature-visual">
            <FeatureScreenShowcase
              theme={theme}
              layoutGroup="runtimes"
              inspectLabel={m.heroExpandScreenshot()}
              tabs={[
                { id: "node", label: m.featRuntimesTab1(), shot: "node" },
                { id: "path", label: m.featRuntimesTab2(), shot: "path" },
                { id: "packages", label: m.featRuntimesTab3(), shot: "packages" },
              ]}
            />
          </div>
        </div>
      </div>
    </section>
  );
}
