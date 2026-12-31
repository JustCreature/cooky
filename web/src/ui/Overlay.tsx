import { useLayoutEffect, useRef } from "react";
import { Modal, type ModalProps, type ViewInstance } from "react-native";

/**
 * A layer above the app, for dialogs and menus. The one of react-native-web is "fixed", and after the keyboard of an iPad, Safari draws
 * fixed things in another place than where it looks for them: taps miss their buttons. The page itself never scrolls, so "absolute" is the same place.
 */
export function Overlay(props: ModalProps) {
  const layer = useRef<ViewInstance>(null);
  useLayoutEffect(() => {
    const content = layer.current as unknown as HTMLElement | null;
    const focusTrap = content?.parentElement;
    const outside = focusTrap?.parentElement;
    if (!content || !focusTrap || !outside) return; // it is closed
    content.style.position = outside.style.position = "absolute";
    focusTrap.style.position = "static"; // it has no height, so the content must not be measured by it
  });
  return <Modal ref={layer} transparent {...props} />;
}
