import { createFileRoute } from "@tanstack/react-router";
import { MotionConfig } from "motion/react";
import { useEffect, useState } from "react";
import { EcosystemStrip } from "@/components/EcosystemStrip";
import { FaqSection, getLandingFaqItems } from "@/components/FaqSection";
import { FeatureAiCenter } from "@/components/FeatureAiCenter";
import { FeatureApiClient } from "@/components/FeatureApiClient";
import { FeatureDatabases } from "@/components/FeatureDatabases";
import { FeatureInfra } from "@/components/FeatureInfra";
import { FeatureProjects } from "@/components/FeatureProjects";
import { FeatureRuntimes } from "@/components/FeatureRuntimes";
import { FeatureServers } from "@/components/FeatureServers";
import { FeatureSystemTray } from "@/components/FeatureSystemTray";
import { FinalCta } from "@/components/FinalCta";
import { Footer } from "@/components/Footer";
import { Hero } from "@/components/Hero";
import { InstallSection } from "@/components/InstallSection";
import { Navbar } from "@/components/Navbar";
import { PerformanceHooks } from "@/components/PerformanceHooks";
import { ReplacesSection } from "@/components/ReplacesSection";
import { SafetySection } from "@/components/SafetySection";
import type { Locale } from "@/config/locales";
import { getLocale } from "@/integrations/i18n/paraglide/runtime";
import { getLatestRelease } from "@/integrations/releases";
import { pageHead } from "@/integrations/seo";
import { type DetectedPlatform, detectPlatform } from "@/lib/os";
import { useRevealObserver } from "@/lib/reveal";
import { useTheme } from "@/lib/theme";

export const Route = createFileRoute("/")({
  loader: () => getLatestRelease(),
  head: () => {
    const locale = getLocale() as Locale;
    return pageHead(locale, {
      path: "/",
      includeSoftwareApp: true,
      faq: getLandingFaqItems(locale),
    });
  },
  component: LandingPage,
});

function LandingPage() {
  const release = Route.useLoaderData();
  const { theme, toggleTheme } = useTheme();
  const [platform, setPlatform] = useState<DetectedPlatform>({ os: "macos", arch: "arm64" });

  useRevealObserver();

  useEffect(() => {
    setPlatform(detectPlatform());
  }, []);

  return (
    <MotionConfig reducedMotion="user">
      <Navbar theme={theme} onToggleTheme={toggleTheme} />
      <main>
        <Hero release={release} platform={platform} theme={theme} onToggleTheme={toggleTheme} />
        <PerformanceHooks />
        <EcosystemStrip theme={theme} />
        <FeatureRuntimes theme={theme} />
        <FeatureDatabases theme={theme} />
        <FeatureApiClient theme={theme} />
        <FeatureServers theme={theme} />
        <FeatureProjects theme={theme} />
        <FeatureInfra theme={theme} />
        <FeatureAiCenter theme={theme} />
        <FeatureSystemTray theme={theme} />
        <SafetySection />
        <ReplacesSection />
        <InstallSection release={release} platform={platform} />
        <FaqSection />
        <FinalCta release={release} />
      </main>
      <Footer release={release} />
    </MotionConfig>
  );
}
