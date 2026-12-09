import {
  Lightbox,
  LightboxBackdrop,
  LightboxBody,
  LightboxCloseIcon,
  LightboxContent,
  LightboxImage,
  LightboxPositioner,
} from "@moduix/react/lightbox";
import { Maximize2 } from "lucide-react";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { useState } from "react";
import type { ColorScheme } from "@/lib/theme";

export interface ScreenTab {
  id: string;
  label: string;
  shot: string;
  caption?: string;
}

interface FeatureScreenShowcaseProps {
  tabs: ScreenTab[];
  theme: ColorScheme;
  layoutGroup: string;
  darkSurface?: boolean;
  inspectLabel: string;
  defaultTabId?: string;
  forceDarkShot?: boolean;
}

export function FeatureScreenShowcase({
  tabs,
  theme,
  layoutGroup,
  darkSurface = false,
  inspectLabel,
  defaultTabId,
  forceDarkShot = false,
}: FeatureScreenShowcaseProps) {
  const [activeId, setActiveId] = useState(defaultTabId ?? tabs[0]?.id ?? "");
  const [lightboxOpen, setLightboxOpen] = useState(false);
  const prefersReducedMotion = useReducedMotion();

  const current = tabs.find((t) => t.id === activeId) ?? tabs[0];
  if (!current) return null;
  const shotTheme = forceDarkShot ? "dark" : theme;
  const src = `/screenshots/${current.shot}-${shotTheme}.webp`;

  return (
    <div className="fscreen-wrap" data-dark={darkSurface || undefined}>
      {tabs.length > 1 ? (
        <div className="fscreen-tabs" role="tablist">
          {tabs.map((tab) => {
            const selected = tab.id === current.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={selected}
                className="fscreen-tab"
                data-active={selected}
                onClick={() => setActiveId(tab.id)}
              >
                {selected ? (
                  <motion.span
                    layoutId={`fscreen-pill-${layoutGroup}`}
                    className="fscreen-tab-bg"
                    transition={{ type: "spring", stiffness: 480, damping: 36 }}
                  />
                ) : null}
                <span className="fscreen-tab-label">{tab.label}</span>
              </button>
            );
          })}
        </div>
      ) : null}

      <button
        type="button"
        className="fscreen-frame"
        onClick={() => setLightboxOpen(true)}
        aria-label={`${inspectLabel}: ${current.label}`}
      >
        <AnimatePresence mode="wait" initial={false}>
          <motion.img
            key={`${current.shot}-${shotTheme}`}
            src={src}
            alt={`Hearth 1.5 · ${current.label}`}
            className="fscreen-img"
            width={2240}
            height={1435}
            loading="lazy"
            decoding="async"
            initial={prefersReducedMotion ? false : { opacity: 0.35, scale: 0.992 }}
            animate={{ opacity: 1, scale: 1 }}
            exit={prefersReducedMotion ? undefined : { opacity: 0.35 }}
            transition={{ duration: 0.18 }}
          />
        </AnimatePresence>
        <span className="fscreen-zoom-badge">
          <Maximize2 size={12} aria-hidden="true" />
          <span>{inspectLabel}</span>
        </span>
      </button>

      {current.caption ? <p className="fscreen-caption">{current.caption}</p> : null}

      <Lightbox open={lightboxOpen} onOpenChange={(details) => setLightboxOpen(details.open)}>
        <LightboxBackdrop />
        <LightboxPositioner>
          <LightboxContent className="hearth-lightbox">
            <LightboxCloseIcon />
            <LightboxBody>
              <LightboxImage
                src={src}
                alt={`Hearth 1.5 · ${current.label}`}
                width={2240}
                height={1435}
                closeOnClick
              />
            </LightboxBody>
          </LightboxContent>
        </LightboxPositioner>
      </Lightbox>
    </div>
  );
}
