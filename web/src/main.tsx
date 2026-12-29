import "@fontsource-variable/atkinson-hyperlegible-next/wght.css";
import "@fontsource/ibm-plex-sans-devanagari/devanagari-400.css";
import "@fontsource/ibm-plex-sans-devanagari/devanagari-600.css";
import "hosanna-ui/styles.css";
import "./app.css";

import { ThemeProvider, ToastProvider, TooltipProvider } from "hosanna-ui";
import { MotionConfig } from "motion/react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { guest } from "./data";

if (!guest && "serviceWorker" in navigator && import.meta.env.PROD) {
  void navigator.serviceWorker.register("/sw.js").then((r) => {
    // An app that stays open for days still hears of a new build.
    let last = Date.now();
    document.addEventListener("visibilitychange", () => { if (!document.hidden && Date.now() - last > 15 * 60e3) { last = Date.now(); void r.update().catch(() => {}); } });
  });
  // A new build takes over at the next quiet moment, not in the middle of something.
  let fresh = false;
  navigator.serviceWorker.addEventListener("controllerchange", () => { fresh = true; });
  const had = !!navigator.serviceWorker.controller;
  document.addEventListener("visibilitychange", () => { if (fresh && had && document.hidden && !document.documentElement.dataset.mini && !document.documentElement.dataset.busy) location.reload(); });
}

createRoot(document.getElementById("root")!).render(
  <ThemeProvider defaultTheme="dark" storageKey="nexus-theme">
    <TooltipProvider><ToastProvider position="bottom-center" max={2}><MotionConfig reducedMotion="user"><App /></MotionConfig></ToastProvider></TooltipProvider>
  </ThemeProvider>,
);
