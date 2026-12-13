import { Cpu, ShieldCheck, Sparkles, Zap } from "lucide-react";
import { motion, useReducedMotion } from "motion/react";
import * as m from "@/integrations/i18n/paraglide/messages";

export function PerformanceHooks() {
  const prefersReducedMotion = useReducedMotion();

  const hooks = [
    {
      value: m.hook1Value(),
      label: m.hook1Label(),
      desc: m.hook1Desc(),
      icon: Zap,
      accent: true,
    },
    {
      value: m.hook2Value(),
      label: m.hook2Label(),
      desc: m.hook2Desc(),
      icon: Cpu,
      accent: false,
    },
    {
      value: m.hook3Value(),
      label: m.hook3Label(),
      desc: m.hook3Desc(),
      icon: ShieldCheck,
      accent: false,
    },
    {
      value: m.hook4Value(),
      label: m.hook4Label(),
      desc: m.hook4Desc(),
      icon: Sparkles,
      accent: false,
    },
  ];

  return (
    <section className="hooks-section" aria-label={m.hooksAriaLabel()}>
      <div className="container">
        <div className="hooks-grid">
          {hooks.map((item, idx) => {
            const Icon = item.icon;
            return (
              <motion.article
                key={item.label}
                className="hook-card"
                data-accent={item.accent || undefined}
                initial={prefersReducedMotion ? false : { opacity: 0, y: 16 }}
                whileInView={{ opacity: 1, y: 0 }}
                viewport={{ once: true, amount: 0.25 }}
                transition={{ duration: 0.36, delay: idx * 0.06 }}
              >
                <div className="hook-card-top">
                  <span className="hook-icon" aria-hidden="true">
                    <Icon size={16} strokeWidth={2} />
                  </span>
                  <span className="hook-value mono">{item.value}</span>
                </div>
                <h2 className="hook-label">{item.label}</h2>
                <p className="hook-desc">{item.desc}</p>
              </motion.article>
            );
          })}
        </div>

        {/* Visual RAM Comparison: Electron Dev Stack vs Hearth Go + MyGo */}
        <motion.div
          className="ram-compare-card"
          initial={prefersReducedMotion ? false : { opacity: 0, y: 18 }}
          whileInView={{ opacity: 1, y: 0 }}
          viewport={{ once: true, amount: 0.3 }}
          transition={{ duration: 0.4 }}
        >
          <div className="ram-compare-head">
            <div>
              <span className="eyebrow-label">{m.ramCompareEyebrow()}</span>
              <h3>{m.ramCompareTitle()}</h3>
            </div>
            <span className="ram-compare-badge mono">{m.ramCompareBadge()}</span>
          </div>

          <div className="ram-bars">
            <div className="ram-bar-row">
              <div className="ram-bar-meta">
                <strong>{m.ramCompareOtherLabel()}</strong>
                <span className="mono ram-bar-num ram-bar-num-muted">~2,450 MB</span>
              </div>
              <div className="ram-bar-track">
                <motion.div
                  className="ram-bar-fill ram-bar-fill-other"
                  initial={prefersReducedMotion ? { scaleX: 1 } : { scaleX: 0 }}
                  whileInView={{ scaleX: 1 }}
                  viewport={{ once: true, amount: 0.4 }}
                  transition={{ duration: 0.75, ease: [0.22, 1, 0.36, 1] }}
                >
                  <span className="ram-seg" style={{ width: "44%" }}>
                    Docker Desktop
                  </span>
                  <span className="ram-seg" style={{ width: "26%" }}>
                    Lens
                  </span>
                  <span className="ram-seg" style={{ width: "18%" }}>
                    DB Client
                  </span>
                  <span className="ram-seg" style={{ width: "12%" }}>
                    Tray
                  </span>
                </motion.div>
              </div>
            </div>

            <div className="ram-bar-row">
              <div className="ram-bar-meta">
                <strong className="ram-hearth-name">
                  <img src="/app-icon.png" alt="" width={18} height={18} className="brand-icon" />
                  <span>{m.ramCompareHearthLabel()}</span>
                </strong>
                <span className="mono ram-bar-num ram-bar-num-accent">~70 MB idle</span>
              </div>
              <div className="ram-bar-track">
                <motion.div
                  className="ram-bar-fill ram-bar-fill-hearth"
                  style={{ width: "6.5%" }}
                  initial={prefersReducedMotion ? { scaleX: 1 } : { scaleX: 0 }}
                  whileInView={{ scaleX: 1 }}
                  viewport={{ once: true, amount: 0.4 }}
                  transition={{ duration: 0.55, delay: 0.18, ease: [0.22, 1, 0.36, 1] }}
                />
                <span className="ram-bar-callout">{m.ramCompareCallout()}</span>
              </div>
            </div>
          </div>
        </motion.div>
      </div>
    </section>
  );
}
