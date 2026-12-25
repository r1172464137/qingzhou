import { useSyncExternalStore } from "react";

// Columns need this much room beside the menu (Tailwind's xl); below it the
// figures go under the name. Only one of the two variants is mounted.
const media = window.matchMedia("(min-width: 80rem)");
const subscribe = (onChange: () => void) => {
  media.addEventListener("change", onChange);

  return () => media.removeEventListener("change", onChange);
};
const getSnapshot = () => media.matches;

export function useWideNodeLayout() {
  return useSyncExternalStore(subscribe, getSnapshot);
}
