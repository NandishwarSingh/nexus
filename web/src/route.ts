import { useSyncExternalStore } from "react";

/** Hash routes, so the phone's own back gesture works without a server. */
export function useRoute() {
  const h = useSyncExternalStore((f) => { addEventListener("hashchange", f); return () => removeEventListener("hashchange", f); }, () => location.hash);
  const [path, query = ""] = h.replace(/^#\/?/, "").split("?");
  const [page = "", id = ""] = path.split("/");
  return { page: page || "home", id: decodeURIComponent(id), query: new URLSearchParams(query) };
}
export const go = (to: string) => { location.hash = to; };
