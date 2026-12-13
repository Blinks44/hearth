import { Link } from "@tanstack/react-router";
import { ArrowRight, Brain, Check, Gauge, Plug, Puzzle, Sparkles } from "lucide-react";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { useState } from "react";
import { CopyButton } from "@/components/CopyButton";
import { FeatureScreenShowcase } from "@/components/FeatureScreenShowcase";
import * as m from "@/integrations/i18n/paraglide/messages";
import type { ColorScheme } from "@/lib/theme";

interface FeatureAiCenterProps {
  theme: ColorScheme;
}

type AiTabId = "quotas" | "mcp" | "skills" | "models" | "usage";

const AI_QUOTA_PREVIEW = [
  { name: "Claude Code", window: "5h session · resets in 2h 15m", pct: 62, tone: "ok" as const },
  { name: "Codex", window: "5h session · on pace", pct: 82, tone: "ok" as const },
  { name: "Antigravity", window: "5h · resets in 52m", pct: 14, tone: "warn" as const },
];

const MCP_TOOLS = [
  "get_summary",
  "get_projects",
  "get_docker",
  "get_kubernetes",
  "get_ports_and_databases",
  "get_ai_quotas",
  "propose_fix",
  "propose_cleanup",
];

export function FeatureAiCenter({ theme }: FeatureAiCenterProps) {
  const [activeTab, setActiveTab] = useState<AiTabId>("quotas");
  const prefersReducedMotion = useReducedMotion();

  const tabs: Array<{ id: AiTabId; label: string; shot: string; icon: typeof Gauge }> = [
    { id: "quotas", label: m.featAiTabQuotas(), shot: "ai-quotas", icon: Gauge },
    { id: "mcp", label: m.featAiTabMcp(), shot: "ai-mcp", icon: Plug },
    { id: "skills", label: m.featAiTabSkills(), shot: "ai-skills", icon: Puzzle },
    { id: "models", label: m.featAiTabModels(), shot: "ai-models", icon: Brain },
    { id: "usage", label: m.featAiTabUsage(), shot: "ai-usage", icon: Sparkles },
  ];

  const currentTab = tabs.find((t) => t.id === activeTab) ?? tabs[0];
  if (!currentTab) return null;

  return (
    <section id="feature-ai" className="ai-dark-band" data-reveal>
      <div className="container">
        <div className="ai-dark-header">
          <span className="pill ai-dark-pill">{m.featAiPill()}</span>
          <h2 className="ai-dark-title">{m.featAiTitle()}</h2>
          <p className="ai-dark-subtitle">{m.featAiDesc()}</p>
        </div>

        {/* Spring-animated Dark Tab Switcher */}
        <div className="ai-tab-strip" role="tablist" aria-label="AI Command Center features">
          {tabs.map((tab) => {
            const Icon = tab.icon;
            const selected = tab.id === activeTab;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={selected}
                className="ai-tab-btn"
                data-active={selected}
                onClick={() => setActiveTab(tab.id)}
              >
                {selected ? (
                  <motion.span
                    layoutId="ai-center-tab-pill"
                    className="ai-tab-pill-bg"
                    transition={{ type: "spring", stiffness: 460, damping: 35 }}
                  />
                ) : null}
                <Icon size={14} className="ai-tab-ico" aria-hidden="true" />
                <span className="ai-tab-label">{tab.label}</span>
              </button>
            );
          })}
        </div>

        <div className="ai-stage-grid">
          {/* Left: Real Dark Retina Screenshot */}
          <div className="ai-stage-screen">
            <FeatureScreenShowcase
              key={currentTab.id}
              theme={theme}
              forceDarkShot
              darkSurface
              layoutGroup={`ai-${currentTab.id}`}
              inspectLabel={m.heroExpandScreenshot()}
              tabs={[{ id: currentTab.id, label: currentTab.label, shot: currentTab.shot }]}
            />
          </div>

          {/* Right: Contextual Interactive Detail Card */}
          <div className="ai-stage-side">
            <AnimatePresence mode="wait" initial={false}>
              <motion.div
                key={activeTab}
                className="ai-side-card"
                initial={prefersReducedMotion ? false : { opacity: 0, y: 10 }}
                animate={{ opacity: 1, y: 0 }}
                exit={prefersReducedMotion ? undefined : { opacity: 0, y: -6 }}
                transition={{ duration: 0.18 }}
              >
                {activeTab === "quotas" ? (
                  <>
                    <div className="ai-side-eyebrow">18 providers · zero background calls</div>
                    <h3>{m.featAiQuotasHeading()}</h3>
                    <p>{m.featAiQuotasBody()}</p>
                    <div className="ai-quota-bars">
                      {AI_QUOTA_PREVIEW.map((q) => (
                        <div key={q.name} className="ai-quota-row">
                          <div className="ai-quota-head">
                            <strong>{q.name}</strong>
                            <span className="mono">{q.pct}%</span>
                          </div>
                          <div className="ai-quota-track">
                            <motion.div
                              className="ai-quota-fill"
                              data-tone={q.tone}
                              initial={{ width: 0 }}
                              animate={{ width: `${q.pct}%` }}
                              transition={{ duration: 0.5, ease: [0.22, 1, 0.36, 1] }}
                            />
                          </div>
                          <span className="ai-quota-sub">{q.window}</span>
                        </div>
                      ))}
                    </div>
                  </>
                ) : activeTab === "mcp" ? (
                  <>
                    <div className="ai-side-eyebrow">{m.mcpEyebrow()}</div>
                    <h3>{m.mcpTitle()}</h3>
                    <p>{m.mcpDesc()}</p>
                    <div className="ai-mcp-cmd-box">
                      <code className="mono">hearth mcp</code>
                      <CopyButton text="hearth mcp" label={m.mcpCopy()} />
                    </div>
                    <div className="ai-mcp-tools-wrap">
                      {MCP_TOOLS.map((tool) => (
                        <span
                          key={tool}
                          className="ai-mcp-tool-chip mono"
                          data-propose={tool.startsWith("propose_") || undefined}
                        >
                          {tool}
                        </span>
                      ))}
                    </div>
                    <p className="ai-side-footnote">{m.mcpFootnote()}</p>
                  </>
                ) : activeTab === "skills" ? (
                  <>
                    <div className="ai-side-eyebrow">~/.agents/skills · symlinks</div>
                    <h3>{m.featAiSkillsHeading()}</h3>
                    <p>{m.featAiSkillsBody()}</p>
                    <ul className="ai-side-list">
                      <li>
                        <Check size={13} aria-hidden="true" />
                        <span>{m.tabAiBullet1()}</span>
                      </li>
                      <li>
                        <Check size={13} aria-hidden="true" />
                        <span>{m.tabAiBullet2()}</span>
                      </li>
                      <li>
                        <Check size={13} aria-hidden="true" />
                        <span>Import from GitHub / GitLab / Anthropic / Vercel / skills.sh</span>
                      </li>
                    </ul>
                  </>
                ) : activeTab === "models" ? (
                  <>
                    <div className="ai-side-eyebrow">Ollama · LM Studio · MLX · llama.cpp</div>
                    <h3>{m.featAiModelsHeading()}</h3>
                    <p>{m.featAiModelsBody()}</p>
                    <div className="ai-model-pill-list">
                      <div className="ai-model-row">
                        <span className="mono">qwen2.5-coder:14b</span>
                        <span className="ai-model-vram mono">9.6 GB VRAM · 100% GPU</span>
                      </div>
                      <div className="ai-model-row">
                        <span className="mono">llama3.3:70b</span>
                        <span className="ai-model-vram mono">42.5 GB · Q4_K_M</span>
                      </div>
                    </div>
                  </>
                ) : (
                  <>
                    <div className="ai-side-eyebrow">Local session logs · 0 cloud upload</div>
                    <h3>{m.featAiUsageHeading()}</h3>
                    <p>{m.featAiUsageBody()}</p>
                    <div className="ai-usage-kpis">
                      <div>
                        <span className="mono ai-kpi-val">$7.29</span>
                        <span className="ai-kpi-lbl">Today · 3.6M tokens</span>
                      </div>
                      <div>
                        <span className="mono ai-kpi-val">in / out / cache</span>
                        <span className="ai-kpi-lbl">Per-model breakdown</span>
                      </div>
                    </div>
                  </>
                )}

                <div className="ai-side-foot-link">
                  <Link to="/guides/ai-agents-mcp/" className="ai-guide-link">
                    <span>{m.whoCard2Cta()}</span>
                    <ArrowRight size={14} aria-hidden="true" />
                  </Link>
                </div>
              </motion.div>
            </AnimatePresence>
          </div>
        </div>
      </div>
    </section>
  );
}
