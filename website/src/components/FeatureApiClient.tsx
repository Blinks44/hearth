import { Check } from "lucide-react";
import { FeatureScreenShowcase } from "@/components/FeatureScreenShowcase";
import * as m from "@/integrations/i18n/paraglide/messages";
import type { ColorScheme } from "@/lib/theme";

interface FeatureApiClientProps {
  theme: ColorScheme;
}

export function FeatureApiClient({ theme }: FeatureApiClientProps) {
  return (
    <section id="feature-api" className="feature-band" data-reveal>
      <div className="container">
        <div className="feature-split">
          <div className="feature-copy">
            <span className="pill pill-accent">{m.featApiPill()}</span>
            <h2 className="feature-title">{m.featApiTitle()}</h2>
            <p className="feature-desc">{m.featApiDesc()}</p>

            <ul className="feature-bullets">
              {[m.featApiB1(), m.featApiB2(), m.featApiB3(), m.featApiB4()].map((bullet) => (
                <li key={bullet}>
                  <span className="check-dot" aria-hidden="true">
                    <Check size={12} strokeWidth={2.8} />
                  </span>
                  <span>{bullet}</span>
                </li>
              ))}
            </ul>

            <div className="infra-chips-row">
              <span className="infra-chip mono">.http / .rest files</span>
              <span className="infra-chip mono">curl · OpenAPI · Postman</span>
              <span className="infra-chip mono">Prod guard + Keychain</span>
              <span className="infra-chip mono">Live webhook replay</span>
            </div>
          </div>

          <div className="feature-visual">
            <FeatureScreenShowcase
              theme={theme}
              layoutGroup="api"
              inspectLabel={m.heroExpandScreenshot()}
              tabs={[
                { id: "workspace", label: m.featApiTab1(), shot: "api" },
                { id: "traffic", label: m.featApiTab2(), shot: "api-traffic" },
              ]}
            />
          </div>
        </div>
      </div>
    </section>
  );
}
