import { Link } from "@tanstack/react-router";
import { ArrowRight, Check } from "lucide-react";
import { FeatureScreenShowcase } from "@/components/FeatureScreenShowcase";
import * as m from "@/integrations/i18n/paraglide/messages";
import type { ColorScheme } from "@/lib/theme";

interface FeatureInfraProps {
  theme: ColorScheme;
}

export function FeatureInfra({ theme }: FeatureInfraProps) {
  return (
    <section id="feature-infra" className="feature-band feature-band-tinted" data-reveal>
      <div className="container">
        <div className="feature-split feature-split-reverse">
          <div className="feature-copy">
            <span className="pill pill-info">{m.featInfraPill()}</span>
            <h2 className="feature-title">{m.featInfraTitle()}</h2>
            <p className="feature-desc">{m.featInfraDesc()}</p>

            <ul className="feature-bullets">
              {[m.featInfraB1(), m.featInfraB2(), m.featInfraB3(), m.featInfraB4()].map(
                (bullet) => (
                  <li key={bullet}>
                    <span className="check-dot" aria-hidden="true">
                      <Check size={12} strokeWidth={2.8} />
                    </span>
                    <span>{bullet}</span>
                  </li>
                ),
              )}
            </ul>

            <div className="infra-chips-row">
              <span className="infra-chip mono">Colima + inotify HMR</span>
              <span className="infra-chip mono">Multi-tab exec terminal</span>
              <span className="infra-chip mono">client-go · ⌘⇧K switcher</span>
              <span className="infra-chip mono">Helm diff &amp; rollback</span>
            </div>

            <div className="feature-link-row">
              <Link to="/alternatives/docker-desktop/" className="seo-inline-link">
                <span>{m.replacesRow1Cta()}</span>
                <ArrowRight size={14} aria-hidden="true" />
              </Link>
              <Link to="/alternatives/lens-freelens/" className="seo-inline-link">
                <span>{m.replacesRow2Cta()}</span>
                <ArrowRight size={14} aria-hidden="true" />
              </Link>
            </div>
          </div>

          <div className="feature-visual">
            <FeatureScreenShowcase
              theme={theme}
              layoutGroup="infra"
              inspectLabel={m.heroExpandScreenshot()}
              tabs={[
                { id: "docker", label: m.featInfraTab1(), shot: "docker" },
                { id: "k8s", label: m.featInfraTab2(), shot: "kubernetes" },
                { id: "ports", label: m.featInfraTab3(), shot: "ports" },
              ]}
            />
          </div>
        </div>
      </div>
    </section>
  );
}
