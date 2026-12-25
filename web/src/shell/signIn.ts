import { showToast } from "../ui/toast";

/**
 * The Spotify sign-in ends with a page load, so the server reports a failure in the address: `/?music=failed`.
 * The address is cleaned, because iPadOS reloads suspended pages and would show the message again.
 */
export function reportFailedSignIn() {
  const address = new URL(window.location.href);
  if (address.searchParams.get("music") !== "failed") return;
  showToast("The Spotify sign-in did not work. Please try again.");
  address.searchParams.delete("music");
  window.history.replaceState(null, "", address);
}
