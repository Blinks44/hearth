import { Link } from "@tanstack/react-router";
import { ArrowRight, Check, Database, RotateCcw } from "lucide-react";
import { AnimatePresence, motion } from "motion/react";
import { useState } from "react";
import { FeatureScreenShowcase } from "@/components/FeatureScreenShowcase";
import * as m from "@/integrations/i18n/paraglide/messages";
import type { ColorScheme } from "@/lib/theme";

interface FeatureDatabasesProps {
  theme: ColorScheme;
}

const INITIAL_ROWS = [
  { id: 1, email: "anna@northwind.dev", plan: "pro", country: "DE" },
  { id: 2, email: "mark@acme.io", plan: "team", country: "US" },
  { id: 3, email: "sofia@kestrel.app", plan: "pro", country: "SE" },
];

const PLAN_CYCLE: Record<string, string> = {
  pro: "enterprise",
  team: "enterprise",
  enterprise: "pro",
};

export function FeatureDatabases({ theme }: FeatureDatabasesProps) {
  const [staged, setStaged] = useState<Record<number, string>>({ 1: "enterprise" });
  const [committed, setCommitted] = useState(false);

  const togglePlan = (id: number, currentVal: string) => {
    setCommitted(false);
    const base = INITIAL_ROWS.find((r) => r.id === id)?.plan ?? "pro";
    const next = PLAN_CYCLE[currentVal] ?? "enterprise";
    setStaged((prev) => {
      const copy = { ...prev };
      if (next === base) {
        delete copy[id];
      } else {
        copy[id] = next;
      }
      return copy;
    });
  };

  const stagedEntries = Object.entries(staged);

  return (
    <section id="feature-databases" className="feature-band feature-band-tinted" data-reveal>
      <div className="container">
        <div className="feature-split feature-split-reverse">
          <div className="feature-copy">
            <span className="pill pill-info">{m.featDbPill()}</span>
            <h2 className="feature-title">{m.featDbTitle()}</h2>
            <p className="feature-desc">{m.featDbDesc()}</p>

            <ul className="feature-bullets">
              {[m.featDbB1(), m.featDbB2(), m.featDbB3()].map((bullet) => (
                <li key={bullet}>
                  <span className="check-dot" aria-hidden="true">
                    <Check size={12} strokeWidth={2.8} />
                  </span>
                  <span>{bullet}</span>
                </li>
              ))}
            </ul>

            {/* Interactive Staged SQL Transaction Sandbox */}
            <div className="interactive-mini-card">
              <div className="mini-card-head">
                <div className="mini-card-title">
                  <Database size={14} aria-hidden="true" />
                  <span className="mono">billing-local.sqlite · customers</span>
                </div>
                <span className="mini-hint">{m.featDbClickHint()}</span>
              </div>

              <div className="db-mini-table">
                <div className="db-mini-row db-mini-head mono">
                  <span>id</span>
                  <span>email</span>
                  <span>plan</span>
                  <span>country</span>
                </div>
                {INITIAL_ROWS.map((row) => {
                  const editedVal = staged[row.id];
                  const val = editedVal ?? row.plan;
                  const isDirty = Boolean(editedVal);
                  return (
                    <div key={row.id} className="db-mini-row" data-dirty={isDirty || undefined}>
                      <span className="mono db-pk">{row.id}</span>
                      <span className="mono db-email">{row.email}</span>
                      <button
                        type="button"
                        className="db-cell-btn mono"
                        data-dirty={isDirty || undefined}
                        onClick={() => togglePlan(row.id, val)}
                      >
                        {val}
                      </button>
                      <span className="mono db-country">{row.country}</span>
                    </div>
                  );
                })}
              </div>

              <AnimatePresence mode="wait">
                {committed ? (
                  <motion.div
                    key="committed"
                    className="db-sql-preview"
                    data-committed="true"
                    initial={{ opacity: 0, y: 4 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0 }}
                  >
                    <span className="mono">{m.featDbCommittedMsg()}</span>
                    <button
                      type="button"
                      className="mini-action-link"
                      onClick={() => {
                        setCommitted(false);
                        setStaged({ 1: "enterprise" });
                      }}
                    >
                      <RotateCcw size={12} aria-hidden="true" />
                      <span>{m.safetyResetBtn()}</span>
                    </button>
                  </motion.div>
                ) : stagedEntries.length > 0 ? (
                  <motion.div
                    key="staged"
                    className="db-sql-preview"
                    initial={{ opacity: 0, y: 4 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0 }}
                  >
                    <code className="db-sql-code">
                      BEGIN;{" "}
                      {stagedEntries
                        .map(([id, plan]) => `UPDATE customers SET plan='${plan}' WHERE id=${id};`)
                        .join(" ")}{" "}
                      COMMIT;
                    </code>
                    <div className="db-sql-actions">
                      <button
                        type="button"
                        className="db-discard-btn"
                        onClick={() => setStaged({})}
                      >
                        {m.featDbDiscardBtn()}
                      </button>
                      <button
                        type="button"
                        className="db-apply-btn"
                        onClick={() => setCommitted(true)}
                      >
                        {m.featDbApplyBtn({ count: String(stagedEntries.length) })}
                      </button>
                    </div>
                  </motion.div>
                ) : (
                  <motion.div
                    key="empty"
                    className="db-sql-preview"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 1 }}
                    exit={{ opacity: 0 }}
                  >
                    <span className="mono" style={{ color: "var(--hearth-text-muted)" }}>
                      {m.featDbNoEdits()}
                    </span>
                  </motion.div>
                )}
              </AnimatePresence>
            </div>

            <div className="feature-link-row">
              <Link to="/alternatives/tableplus-dbeaver/" className="seo-inline-link">
                <span>{m.featDbCompareLink()}</span>
                <ArrowRight size={14} aria-hidden="true" />
              </Link>
              <Link to="/alternatives/dbngin/" className="seo-inline-link">
                <span>{m.replacesRow3Cta()}</span>
                <ArrowRight size={14} aria-hidden="true" />
              </Link>
            </div>
          </div>

          <div className="feature-visual">
            <FeatureScreenShowcase
              theme={theme}
              layoutGroup="databases"
              inspectLabel={m.heroExpandScreenshot()}
              tabs={[
                { id: "viewer", label: m.featDbTab1(), shot: "db-viewer" },
                { id: "servers", label: m.featDbTab2(), shot: "databases" },
              ]}
            />
          </div>
        </div>
      </div>
    </section>
  );
}
