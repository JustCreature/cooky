import { useRef, useState } from "react";
import { Image, StyleSheet, Text, View } from "react-native";

import { api, change } from "../../api/client";
import { formatSeconds } from "../../cooking/timers";
import { color } from "../../theme";
import { Button } from "../../ui/controls";
import { showError } from "../../ui/toast";
import { pictureUrl } from "../fridge/products";
import type { Drop } from "./MediaScreen";

const height = 400;

/** Plays a stored reel with buttons that work with messy hands. */
export function ReelPlayer({ drop }: { drop: Drop }) {
  const video = useRef<HTMLVideoElement>(null);
  const [playing, setPlaying] = useState(false);
  const [slow, setSlow] = useState(false);
  const [time, setTime] = useState({ now: 0, end: 0 });

  if (!drop.has_video) return <NotPlayable drop={drop} />;
  const skip = (seconds: number) => {
    const player = video.current;
    // The duration is NaN until the metadata has arrived. The browser keeps the position until then.
    if (player) player.currentTime = Math.min(Math.max(0, player.currentTime + seconds), player.duration || Infinity);
  };
  const toggle = () => {
    const player = video.current;
    if (!player) return;
    if (player.paused) player.play().catch(showError);
    else player.pause();
  };
  const changeSpeed = () => {
    if (video.current) video.current.playbackRate = slow ? 1 : 0.75;
    setSlow(!slow);
  };
  const update = () => {
    const player = video.current;
    if (player) setTime({ now: player.currentTime, end: Number.isFinite(player.duration) ? player.duration : 0 });
  };
  return (
    <View style={styles.player}>
      <video
        ref={video}
        aria-label={drop.title}
        src={`/api/media/${drop.id}/video`}
        poster={drop.thumbnail && pictureUrl(drop.thumbnail)}
        playsInline
        loop
        preload="metadata"
        onClick={toggle}
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onTimeUpdate={update}
        onLoadedMetadata={update}
        onSeeked={update}
        style={{ width: "100%", height, objectFit: "contain", background: "#000", borderRadius: 10 }}
      />
      <Text role="timer" style={styles.time}>{`${formatSeconds(time.now)} / ${formatSeconds(time.end)}`}</Text>
      <View style={styles.controls}>
        <Button label="-5s" name="Back 5 seconds" onPress={() => skip(-5)} />
        <Button label={playing ? "Pause" : "Play"} name={playing ? "Pause video" : "Play video"} kind="primary" onPress={toggle} />
        <Button label="+5s" name="Forward 5 seconds" onPress={() => skip(5)} />
        <Button label={slow ? "0.75x" : "1x"} name={slow ? "Normal speed" : "Slow down"} onPress={changeSpeed} />
      </View>
    </View>
  );
}

function NotPlayable({ drop }: { drop: Drop }) {
  const retry = () => {
    change("media", api.POST("/api/media/{id}/retry", { params: { path: { id: drop.id } } })).catch(showError);
  };
  return (
    <View style={styles.player}>
      {drop.thumbnail && <Image source={{ uri: pictureUrl(drop.thumbnail) }} resizeMode="contain" style={styles.picture} />}
      {drop.download === "queued" && <Text role="status" aria-label="Download" style={styles.note}>Downloading the reel…</Text>}
      {drop.download === "failed" && (
        <>
          <Text style={styles.note}>The reel could not be downloaded. Try again. For the recipe alone, save the video on your phone and send it to the Telegram bot with “I want to cook this”.</Text>
          <Button label="Try again" onPress={retry} />
        </>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  player: { gap: 10, alignItems: "center" },
  controls: { flexDirection: "row", gap: 12 },
  time: { color: color.muted, fontSize: 15, fontVariant: ["tabular-nums"] },
  picture: { width: "100%", height },
  note: { color: color.text, fontSize: 16, textAlign: "center", paddingVertical: 12 },
});
