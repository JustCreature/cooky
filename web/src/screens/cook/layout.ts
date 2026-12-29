import { useWindowDimensions } from "react-native";

import { useKept } from "../../ui/kept";
import { usePanes } from "../../ui/Scroller";

const listWidth = 270;
const gap = 12;

interface Layout {
  /** The list and the parts of a dish are next to each other, and each of them scrolls on its own. */
  panes: boolean;
  /** There is room for the list next to an open recipe, whether it is hidden or not. */
  beside: boolean;
  listShown: boolean;
  toggleList: () => void;
  /** How wide an open recipe is. */
  room: number;
}

export function useLayout(): Layout {
  const { width } = useWindowDimensions();
  const [hidden, toggleList] = useKept("cook.list-hidden");
  const panes = usePanes();
  const beside = width >= 980;
  const listShown = beside && !hidden;
  return { panes, beside, listShown, toggleList, room: width - 2 * gap - (listShown ? listWidth + gap : 0) };
}
