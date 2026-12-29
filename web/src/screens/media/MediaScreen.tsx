import { useEffect, useRef, useState } from "react";
import { StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, change, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { open } from "../../shell/tabs";
import { color } from "../../theme";
import { Button, Card, Field, Note } from "../../ui/controls";
import { useKept } from "../../ui/kept";
import { Pills } from "../../ui/Pills";
import { Scroller, usePanes } from "../../ui/Scroller";
import { showError } from "../../ui/toast";
import { emptied } from "../../ui/typed";
import { useBusy } from "../../ui/useBusy";
import { DropList } from "./DropList";
import { ReelPlayer } from "./ReelPlayer";

export type Drop = Schemas["MediaDrop"];

const platforms = [
  { value: "youtube", label: "YouTube" },
  { value: "instagram", label: "Instagram Reels" },
] as const;

/** The chosen video lives in the address (#media/12), so it survives a reload of the page. */
export function MediaScreen({ id }: { id?: number }) {
  const roomy = useWindowDimensions().width >= 900;
  const panes = usePanes(); // on a narrow screen, one is below the other
  const { data, error } = useData("media", () => unwrap(api.GET("/api/media")));
  const [reels, toggleReels] = useKept("media.reels"); // on a phone, the page starts anew when the address changes
  const chosen = data?.find((drop) => drop.id === id);
  const platform = chosen?.platform ?? (reels ? "instagram" : "youtube");
  const drops = data?.filter((drop) => drop.platform === platform);
  const current = chosen ?? drops?.[0];
  return (
    <View style={[styles.screen, panes && styles.fill]}>
      <View style={styles.header}>
        <Text role="heading" style={styles.title}>Media & Drops</Text>
        <Pills
          label="Platform"
          options={platforms}
          value={platform}
          onChange={(value) => {
            if (reels !== (value === "instagram")) toggleReels();
            open("media");
          }}
        />
        <AddLink onAdded={(drop) => open("media", drop.id)} />
      </View>
      {error && !data && <Note>Could not load the videos: {error}</Note>}
      {data && !current && (
        <Card>
          <Note>Nothing here yet. Paste a link above, or send one to the Telegram bot.</Note>
        </Card>
      )}
      {current && drops && (
        <View style={[styles.columns, roomy && styles.row, panes && styles.fill]}>
          <View style={roomy ? styles.fill : panes ? styles.above : undefined}>
            <Scroller key={current.id}>
              <Player drop={current} />
            </Scroller>
          </View>
          <View style={roomy ? styles.side : panes ? styles.fill : undefined}>
            <DropList drops={drops} current={current.id} />
          </View>
        </View>
      )}
    </View>
  );
}

function AddLink({ onAdded }: { onAdded: (drop: Drop) => void }) {
  const [url, setUrl] = useState("");
  const [busy, setBusy] = useState(false);
  const add = () => {
    if (busy || url.trim().length < 10) return;
    setBusy(true);
    change("media", api.POST("/api/media", { body: { url: url.trim() } }))
      .then((drop) => {
        setUrl(emptied(url));
        onAdded(drop);
      })
      .catch(showError)
      .finally(() => setBusy(false));
  };
  return (
    <View style={styles.add}>
      <Field aria-label="Video link" placeholder="Paste a link" inputMode="url" value={url} onChangeText={setUrl} onSubmitEditing={add} />
      <Button label="Add" name="Add video" disabled={busy || url.trim().length < 10} onPress={add} />
    </View>
  );
}

function Player({ drop }: { drop: Drop }) {
  return (
    <Card>
      <Text role="heading" numberOfLines={2} style={styles.video}>{drop.title}</Text>
      {drop.platform === "youtube" ? (
        // YouTube refuses to play when it does not learn which page embeds the video.
        <iframe
          title={drop.title}
          src={`https://www.youtube-nocookie.com/embed/${drop.video_id}?playsinline=1&rel=0`}
          referrerPolicy="strict-origin-when-cross-origin"
          allow="autoplay; encrypted-media; fullscreen; picture-in-picture"
          style={{ width: "100%", aspectRatio: "16 / 9", border: 0, borderRadius: 10, background: "#000" }}
        />
      ) : (
        <ReelPlayer drop={drop} />
      )}
      <Actions drop={drop} />
      {drop.platform === "instagram" && drop.caption && <Text selectable style={styles.caption}>{drop.caption}</Text>}
    </Card>
  );
}

function Actions({ drop }: { drop: Drop }) {
  const params = { path: { id: drop.id } };
  const { url, recipe_id: recipeId } = drop;
  const writing = drop.recipe === "queued"; // the server knows it, so it is still true after a reload
  const [started, start] = useBusy();
  const before = useRef<{ recipeId?: number }>(undefined); // set by a tap: open the next recipe that appears
  useEffect(() => {
    if (drop.recipe === "failed") before.current = undefined; // a later recipe is somebody else's wish
    else if (before.current && recipeId !== undefined && recipeId !== before.current.recipeId) open("cook", recipeId);
  }, [drop.recipe, recipeId]);
  const cook = () =>
    start(async () => {
      before.current = { recipeId };
      try {
        await change("media", api.POST("/api/media/{id}/recipe", { params }));
      } catch (error) {
        before.current = undefined;
        throw error;
      }
    });
  const remove = () => {
    if (!window.confirm(`Delete ${drop.title}?`)) return;
    change("media", api.DELETE("/api/media/{id}", { params }))
      .then(() => open("media"))
      .catch(showError);
  };
  const again = recipeId !== undefined || drop.recipe === "failed";
  return (
    <>
      <View style={styles.actions}>
        {recipeId !== undefined && !writing && <Button label="Open recipe" icon="cook" kind="primary" onPress={() => open("cook", recipeId)} />}
        <Button
          label={writing ? "Writing the recipe…" : again ? "Write recipe again" : "Turn into recipe"}
          name="Turn into recipe"
          icon="sparkles"
          kind={recipeId !== undefined && !writing ? "plain" : "primary"}
          disabled={started || writing || drop.download === "queued"}
          onPress={cook}
        />
        {url && <Button label="Open original" onPress={() => window.open(url, "_blank", "noopener")} />}
        <Button label="Delete" name="Delete video" kind="danger" onPress={remove} />
      </View>
      {writing && (
        <Text role="status" aria-label="Recipe progress" style={styles.caption}>
          Gemini is watching the video. This can take a few minutes. You can leave or reload this page; the recipe will appear here and in the list.
        </Text>
      )}
      {drop.recipe === "failed" && <Text role="status" aria-label="Recipe problem" style={styles.problem}>{`No recipe: ${drop.recipe_error}`}</Text>}
    </>
  );
}

const styles = StyleSheet.create({
  screen: { gap: 12 },
  header: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 12 },
  title: { color: color.text, fontSize: 28, fontWeight: "700" },
  add: { flexGrow: 1, flexBasis: 240, flexDirection: "row", gap: 8 },
  columns: { gap: 12 },
  row: { flexDirection: "row" },
  above: { flexShrink: 1, maxHeight: "68%" },
  fill: { flex: 1, minWidth: 0 },
  side: { width: 340 },
  video: { color: color.text, fontSize: 18, fontWeight: "700" },
  actions: { flexDirection: "row", flexWrap: "wrap", gap: 8 },
  problem: { color: color.red, fontSize: 15, lineHeight: 22 },
  caption: { color: color.muted, fontSize: 15, lineHeight: 22 },
});
