import * as React from "react";
import * as jsx from "react/jsx-runtime";
import { AnimatePresence, motion } from "motion/react";

/* The pictures of study posts are drawn in code and move with the step being read. They belong to the
 * posts, so they come from the owner's folder as well: one script that exports what's below. It uses the
 * app's own React and motion, which it finds in window.nexusKit. */
interface Drawings {
  Art: React.ComponentType<{ name: string; step: number; cover?: boolean; open?: boolean }>;
  ShortArt: React.ComponentType<{ id: string; beat: number }>;
  /** What goes inside a subject's mark, on a 40 by 40 sheet. */
  marks: Record<string, React.ReactNode>;
}
declare global { interface Window { nexusKit?: unknown } }

let have: Drawings | null = null, from = "";
const subs = new Set<() => void>();
export async function drawings(url: string) {
  if (!url || url === from) return;
  from = url;
  window.nexusKit = { react: React, jsx, motion: { motion, AnimatePresence } };
  try { have = await import(/* @vite-ignore */ url) as Drawings; subs.forEach((f) => f()); } catch { from = ""; }
}
export const useDrawings = () => React.useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => have);

/** A drawing that breaks leaves its plain paper behind, not an empty app. */
export class Safe extends React.Component<{ children: React.ReactNode }, { broken: boolean }> {
  state = { broken: false };
  static getDerivedStateFromError() { return { broken: true }; }
  render() { return this.state.broken ? null : this.props.children; }
}
