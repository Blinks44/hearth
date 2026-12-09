import { Check, Globe, Play, Square } from "lucide-react";
import { motion } from "motion/react";
import { useEffect, useState } from "react";
import { FeatureScreenShowcase } from "@/components/FeatureScreenShowcase";
import * as m from "@/integrations/i18n/paraglide/messages";
import type { ColorScheme } from "@/lib/theme";

interface FeatureProjectsProps {
  theme: ColorScheme;
}

const WORKSPACE_STEPS = [
  { id: "db", label: "PostgreSQL 17 · :5432", detail: "brew service" },
  { id: "compose", label: "docker compose up -d", detail: "redis + mailpit" },
  { id: "script", label: "pnpm run dev · :5173", detail: "managed script" },
  { id: "https", label: "https://billing.localhost", detail: "local CA TLS" },
] as const;

export function FeatureProjects({ theme }: FeatureProjectsProps) {
  const [phase, setPhase] = useState<"idle" | "starting" | "running">("running");
  const [readyCount, setReadyCount] = useState(4);

  useEffect(() => {
    if (phase !== "starting") return;
    if (readyCount >= WORKSPACE_STEPS.length) {
      setPhase("running");
      return;
    }
    const timer = window.setTimeout(() => {
      setReadyCount((c) => c + 1);
    }, 340);
    return () => window.clearTimeout(timer);
  }, [phase, readyCount]);

  const handleToggleWorkspace = () => {
    if (phase === "running" || phase === "starting") {
      setPhase("idle");
      setReadyCount(0);
      return;
    }
    setReadyCount(0);
    setPhase("starting");
  };

  return (
    <section id="feature-projects" className="feature-band" data-reveal>
      <div className="container">
        <div className="feature-split">
          <div className="feature-copy">
            <span className="pill pill-success">{m.featProjPill()}</span>
            <h2 className="feature-title">{m.featProjTitle()}</h2>
            <p className="feature-desc">{m.featProjDesc()}</p>

            <ul className="feature-bullets">
              {[m.featProjB1(), m.featProjB2(), m.featProjB3()].map((bullet) => (
                <li key={bullet}>
                  <span className="check-dot" aria-hidden="true">
                    <Check size={12} strokeWidth={2.8} />
                  </span>
                  <span>{bullet}</span>
                </li>
              ))}
            </ul>

            {/* Interactive 1-Click Workspace Launcher */}
            <div className="interactive-mini-card">
              <div className="mini-card-head">
                <div className="mini-card-title">
                  <Globe size={14} aria-hidden="true" />
                  <span className="mono">billing-api · Workspace Preset</span>
                </div>
                <button
                  type="button"
                  className={
                    phase === "idle" ? "workspace-launch-btn" : "workspace-launch-btn is-stop"
                  }
                  onClick={handleToggleWorkspace}
                >
                  {phase === "idle" ? (
                    <>
                      <Play size={11} fill="currentColor" aria-hidden="true" />
                      <span>{m.featProjStartBtn()}</span>
                    </>
                  ) : (
                    <>
                      <Square size={10} fill="currentColor" aria-hidden="true" />
                      <span>{m.featProjStopBtn()}</span>
                    </>
                  )}
                </button>
              </div>

              <div className="workspace-steps">
                {WORKSPACE_STEPS.map((step, idx) => {
                  const done = idx < readyCount;
                  const active = phase === "starting" && idx === readyCount;
                  return (
                    <motion.div
                      key={step.id}
                      className="workspace-step"
                      data-state={done ? "ready" : active ? "booting" : "idle"}
                      animate={{ opacity: done || active ? 1 : 0.6 }}
                      transition={{ duration: 0.2 }}
                    >
                      <span className="workspace-dot" aria-hidden="true" />
                      <span className="mono workspace-step-name">{step.label}</span>
                      <span className="mono workspace-step-meta">{step.detail}</span>
                      <span className="workspace-step-status">
                        {done
                          ? m.tabProjectsReady()
                          : active
                            ? m.featProjStarting()
                            : m.featProjStopped()}
                      </span>
                    </motion.div>
                  );
                })}
              </div>
            </div>
          </div>

          <div className="feature-visual">
            <FeatureScreenShowcase
              theme={theme}
              layoutGroup="projects"
              inspectLabel={m.heroExpandScreenshot()}
              tabs={[
                { id: "project", label: m.featProjTab1(), shot: "projects" },
                { id: "scaffold", label: m.featProjTab2(), shot: "new-project" },
                { id: "list", label: m.featProjTab3(), shot: "projects-list" },
              ]}
            />
          </div>
        </div>
      </div>
    </section>
  );
}
