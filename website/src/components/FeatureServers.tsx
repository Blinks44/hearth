import { Check } from "lucide-react";
import { FeatureScreenShowcase } from "@/components/FeatureScreenShowcase";
import * as m from "@/integrations/i18n/paraglide/messages";
import type { ColorScheme } from "@/lib/theme";

interface FeatureServersProps {
  theme: ColorScheme;
}

export function FeatureServers({ theme }: FeatureServersProps) {
  return (
    <section id="feature-servers" className="feature-band feature-band-tinted" data-reveal>
      <div className="container">
        <div className="feature-split feature-split-reverse">
          <div className="feature-copy">
            <span className="pill pill-info">{m.featSrvPill()}</span>
            <h2 className="feature-title">{m.featSrvTitle()}</h2>
            <p className="feature-desc">{m.featSrvDesc()}</p>

            <ul className="feature-bullets">
              {[m.featSrvB1(), m.featSrvB2(), m.featSrvB3(), m.featSrvB4()].map((bullet) => (
                <li key={bullet}>
                  <span className="check-dot" aria-hidden="true">
                    <Check size={12} strokeWidth={2.8} />
                  </span>
                  <span>{bullet}</span>
                </li>
              ))}
            </ul>

            <div className="infra-chips-row">
              <span className="infra-chip mono">Zero remote agent</span>
              <span className="infra-chip mono">~/.ssh/config + ProxyJump</span>
              <span className="infra-chip mono">systemd + journalctl -f</span>
              <span className="infra-chip mono">GitHub &amp; GitLab CI logs</span>
            </div>
          </div>

          <div className="feature-visual">
            <FeatureScreenShowcase
              theme={theme}
              layoutGroup="servers"
              inspectLabel={m.heroExpandScreenshot()}
              tabs={[
                { id: "servers", label: m.featSrvTab1(), shot: "servers" },
                { id: "forge", label: m.featSrvTab2(), shot: "forge-repo" },
              ]}
            />
          </div>
        </div>
      </div>
    </section>
  );
}
