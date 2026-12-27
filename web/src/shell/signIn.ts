import { showToast } from "../ui/toast";

/**
 * The Spotify sign-in ends with a page load, so the server reports a failure in the address: `/?music=failed`, or `/?music=unknown`
 * for an account that is not registered in the Spotify dashboard.
 * The address is cleaned, because iPadOS reloads suspended pages and would show the message again.
 */
export function reportFailedSignIn() {
  const address = new URL(window.location.href);
  const problem = address.searchParams.get("music");
  if (!problem) return;
  showToast(
    problem === "unknown"
      ? "Spotify does not know this account for Kitchen Hub yet. Add its email at developer.spotify.com/dashboard under User Management, then connect again."
      : "The Spotify sign-in did not work. Please try again.",
  );
  address.searchParams.delete("music");
  window.history.replaceState(null, "", address);
}
